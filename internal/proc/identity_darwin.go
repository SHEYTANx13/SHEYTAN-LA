//go:build darwin && !ios && cgo

package proc

// Darwin port-owner identity (run 44547031698 §5): an isolated Darwin
// libproc adapter — a small Darwin-only CGo bridge compiled against the
// ACTUAL macOS SDK headers (libproc.h + sys/proc_info.h).
//
// INTERFACE STABILITY (run 44835425398 repair): Apple's libproc.h states
// verbatim — "This header file contains private interfaces to obtain
// process information. These interfaces are subject to change in future
// releases." The functions this adapter calls are therefore NOT a stable
// public API and are never documented as one: this file is the single
// isolated consumer, every answer is validated against the shape the
// INSTALLED SDK headers describe, and a future macOS that changes the
// contract fails typed here instead of producing a guessed port owner.
// No supported public replacement is claimed to exist.
//
// The previous implementation hand-transcribed the XNU proc_info
// structures into Go and invoked the raw __proc_info SYS_PROC_INFO trap.
// Cross-compilation succeeded, but the native suites failed on both macOS
// architectures and the macOS-host iOS lane: a transcription can never be
// proven against the real kernel ABI (the PROC_PIDTBSDINFO flavor was
// transcribed as 3 — the real sys/proc_info.h value is 4, flavor 3 is
// PROC_PIDTASKALLINFO — and the socket_fdinfo layout was modeled with a
// hand-padded union tail that no header corroborates). This file removes
// every transcribed layout: all structure knowledge lives in C, compiled
// against libproc.h + sys/proc_info.h from the SDK, and Go receives only
// scalar answers — no Go-side code depends on an Apple struct layout.
//
// Socket-kind gate (run 44835425398 repair): the TCP local port is read
// ONLY through soi_proto.pri_tcp.tcpsi_ini.insi_lport and ONLY when
// soi_kind equals the SDK-defined SOCKINFO_TCP — the union member named
// by the previous code (soi_proto.insi) does not exist, which is exactly
// the compiler failure all three Darwin lanes reported. Every documented
// non-TCP kind (SOCKINFO_GENERIC, SOCKINFO_IN, SOCKINFO_UN, SOCKINFO_NDRV,
// SOCKINFO_KERN_EVENT, SOCKINFO_KERN_CTL) is decoded without touching any
// union member, and a soi_kind outside the SDK-documented set fails the
// walk through the typed undocumented-kind error — never interpreted.
//
// Adapter surface (libproc.h declarations):
//   proc_listallpids  — every PID (pid-count return)
//   proc_pidinfo      — PROC_PIDLISTFDS (fd walk, byte-count return)
//                       PROC_PIDTBSDINFO (start identity, byte-count return)
//   proc_pidfdinfo    — PROC_PIDFDSOCKETINFO (socket record, byte-count return)
//   proc_pidpath      — executable image path (path-length return)
//
// Failure model (fail closed, work order §5.1):
//   - a candidate that exits mid-walk is skipped (ESRCH → typed gone);
//   - a candidate that cannot be inspected is recorded as inaccessible —
//     if the walk ends without a proven owner the answer is the typed
//     ErrPortOwnerUnknown, never a guess;
//   - a truncated list is retried with a larger buffer and, at the cap,
//     surfaces a typed error — never a silent partial walk;
//   - a socket record whose kind is not a documented SDK kind fails the
//     walk typed — never interpreted through a guessed union view;
//   - every returned byte count is validated against the ABI contract
//     (kernel-ambiguous answers fail closed, never reinterpreted);
//   - a PID alone is never identity: the caller pairs the returned PID
//     with the resolved executable path (and, at the adoption layer,
//     start-time/SHA proofs);
//   - no Go pointer is retained in C: buffers are passed for the duration
//     of one call only and pinned with runtime.KeepAlive.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

/*
#include <errno.h>
#include <libproc.h>
#include <sys/param.h>
#include <sys/proc_info.h>
#include <sys/socket.h>
#include <sys/sysctl.h>
#include <sys/user.h>
#include <netinet/in.h>
#include <string.h>

// c_pid_t_size / c_proc_fdinfo_size / c_socket_fdinfo_size /
// c_bsdinfo_size / c_pathinfo_size report the REAL SDK sizes — the Go
// side never hard-codes a layout byte count.
static int c_pid_t_size(void)          { return (int)sizeof(pid_t); }
static int c_proc_fdinfo_size(void)    { return (int)sizeof(struct proc_fdinfo); }
static int c_socket_fdinfo_size(void)  { return (int)sizeof(struct socket_fdinfo); }
static int c_bsdinfo_size(void)        { return (int)sizeof(struct proc_bsdinfo); }
static int c_pathinfo_size(void)       { return (int)PROC_PIDPATHINFO_SIZE; }

// NOTE (run 44663205295 repair): the previous prelude included
// <sys/limits.h> and read PID_MAX through a C helper. Neither exists in
// the public Apple SDK: sys/limits.h is a BSD header the macOS SDK does
// not ship (fatal error: 'sys/limits.h' file not found) and PID_MAX
// lives in the XNU-PRIVATE sys/proc_internal.h. The pid-space upper
// bound therefore lives on the Go side as the explicit typed constant
// darwinPIDSpaceUpperBound below — the walk stays bounded by an
// explicit maximum allocation with a typed truncation error instead of
// depending on a private or unavailable macro.

// CGO ERRNO PERSISTENCE (run 45323044820 repair — the darwin/attribution
// root cause): cgo's two-result form (r, err := C.f()) surfaces the POSIX
// THREAD'S errno AT CALL RETURN as the Go error — it does NOT reset errno
// first, and a SUCCESSFUL libproc call never touches errno either. A
// failed candidate probe (EPERM for a root-owned process such as launchd,
// ESRCH for a candidate that exited mid-walk) therefore LEFT errno set on
// the calling thread, and EVERY subsequent successful helper call on that
// thread inherited the stale errno as a Go error. On a macOS runner the
// pid list starts at launchd (root): one EPERM classified every later
// candidate as inaccessible/unknown and the ENTIRE attribution family
// failed deterministically on darwin/arm64, darwin/amd64 and the iOS
// lane host — while Linux (pure-Go /proc walk, no cgo errno) stayed
// green. Every helper below now resets errno to 0 BEFORE its libproc
// call, so a successful call always answers err == nil and a real
// failure still carries its exact kernel errno (the typed
// mapProcInfoErrno classes are unchanged; c_start_time already carried
// the pattern). c_pid_at / c_fd_at / c_fdtype_at / c_socket_fields are
// pure memory reads and need no reset.

// c_list_all_pids fills buf with every PID (PROC_ALL_PIDS) through the
// proc_listallpids wrapper. Returns the pid COUNT (the ABI contract of
// proc_listallpids), or -1 with errno set.
static int c_list_all_pids(void *buf, int cap_pids) {
        errno = 0;
        return proc_listallpids(buf, cap_pids * (int)sizeof(pid_t));
}

// c_pid_at reads one decoded pid from the list buffer.
static int c_pid_at(const void *buf, int index) {
        const pid_t *pids = (const pid_t *)buf;
        return (int)pids[index];
}

// ENUMERATION REDUNDANCY (run 45634345922 repair): the hosted macOS lanes
// failed the ENTIRE attribution family across three runs while the
// record-level and metadata probes stayed green — the only stage whose
// failure deterministically kills every live-port query is the WHOLE-TABLE
// enumeration. The walk therefore carries TWO independent enumeration
// sources for the SAME PROC_ALL_PIDS contract: the libproc wrapper
// proc_listallpids (the proc_info LISTPIDS syscall) and the BSD sysctl
// KERN_PROC_ALL (the ps(1) path — a different kernel entry point). One
// source failing is a recorded class and a fallback attempt, not a whole-
// walk fatal; both failing is the typed unknown, with both classes named.
// All structure knowledge (kinfo_proc) stays in C — Go receives pids.

// c_list_pids_sysctl fills buf with up to cap_pids process identifiers
// through the BSD sysctl KERN_PROC_ALL interface. Returns the pid count
// (size/sizeof(struct kinfo_proc)), or -1 with errno set (ENOMEM also
// reports the needed size through *needed_size, the documented sysctl
// resize contract).
static int c_list_pids_sysctl(void *buf, int cap_pids, size_t *needed_size) {
        int mib[2];
        size_t size;

        mib[0] = CTL_KERN;
        mib[1] = KERN_PROC_ALL;
        size = (size_t)cap_pids * sizeof(struct kinfo_proc);
        errno = 0;
        if (sysctl(mib, 2, buf, &size, NULL, 0) != 0) {
                if (errno == ENOMEM && needed_size != NULL) {
                        *needed_size = size;
                }
                return -1;
        }
        return (int)(size / sizeof(struct kinfo_proc));
}

// c_sysctl_pid_at reads one decoded pid from a KERN_PROC_ALL buffer.
static int c_sysctl_pid_at(const void *buf, int index) {
        const struct kinfo_proc *kp = (const struct kinfo_proc *)buf;
        return (int)kp[index].kp_proc.p_pid;
}

// c_list_fds returns the PROC_PIDLISTFDS answer in BYTES for pid
// (the documented proc_pidinfo byte-count contract), or -1 with errno set.
static int c_list_fds(int pid, void *buf, int bytes) {
        errno = 0;
        return (int)proc_pidinfo(pid, PROC_PIDLISTFDS, 0, buf, bytes);
}

// c_fd_at / c_fdtype_at decode one proc_fdinfo record from the list buffer
// through the real header structure — no Go-side layout knowledge.
static int c_fd_at(const void *buf, int index) {
        const struct proc_fdinfo *fds = (const struct proc_fdinfo *)buf;
        return (int)fds[index].proc_fd;
}

static int c_fdtype_at(const void *buf, int index) {
        const struct proc_fdinfo *fds = (const struct proc_fdinfo *)buf;
        return (int)fds[index].proc_fdtype;
}

// c_prox_fdtype_socket is the real sys/proc_info.h descriptor type for
// sockets (PROX_FDTYPE_SOCKET).
static int c_prox_fdtype_socket(void) { return PROX_FDTYPE_SOCKET; }

// c_socket_fdinfo fetches the PROC_PIDFDSOCKETINFO record for one
// descriptor. Returns the byte count written (must equal sizeof(struct
// socket_fdinfo)), or -1 with errno set.
static int c_socket_fdinfo(int pid, int fd, void *buf, int bytes) {
        errno = 0;
        return (int)proc_pidfdinfo(pid, fd, PROC_PIDFDSOCKETINFO, buf, bytes);
}

// c_socket_fields extracts ONLY the scalar fields the listener decision
// needs, from the REAL header structures, and reports which union view the
// record actually carries (run 44835425398 repair: the previous version
// read soi_proto.insi — a member that does not exist in the header union;
// the TCP local port lives at soi_proto.pri_tcp.tcpsi_ini.insi_lport and
// that path is valid ONLY when soi_kind is the SDK's SOCKINFO_TCP).
// Status codes:
//   0  decoded — soi_kind is SOCKINFO_TCP; raw_lport was read through
//      pri_tcp.tcpsi_ini.insi_lport, exactly as the kernel stores it
//      (network byte order in the low half — the Go side owns the ntohs
//      convention and its regression test).
//   1  decoded — soi_kind is a documented NON-TCP kind (SOCKINFO_GENERIC,
//      SOCKINFO_IN, SOCKINFO_UN, SOCKINFO_NDRV, SOCKINFO_KERN_EVENT,
//      SOCKINFO_KERN_CTL); family/protocol/options/kind are the real
//      header values and raw_lport is the explicit -1 non-port sentinel —
//      no union member was interpreted as TCP data.
//  -1  soi_kind is outside every kind the installed SDK documents — the
//      record cannot be interpreted; the Go side fails closed on the
//      typed undocumented-kind error.
static int c_socket_fields(const void *buf, int *family, int *protocol, int *options, int *kind, int *raw_lport) {
        const struct socket_fdinfo *sfi = (const struct socket_fdinfo *)buf;
        *family    = (int)sfi->psi.soi_family;
        *protocol  = (int)sfi->psi.soi_protocol;
        *options   = (int)sfi->psi.soi_options;
        *kind      = (int)sfi->psi.soi_kind;

        switch (sfi->psi.soi_kind) {
        case SOCKINFO_TCP:
                *raw_lport = (int)sfi->psi.soi_proto.pri_tcp.tcpsi_ini.insi_lport;
                return 0;
        case SOCKINFO_GENERIC:
        case SOCKINFO_IN:
        case SOCKINFO_UN:
        case SOCKINFO_NDRV:
        case SOCKINFO_KERN_EVENT:
        case SOCKINFO_KERN_CTL:
                // A real, documented non-TCP kind: the TCP union member
                // MUST NOT be read — mark the record with the non-port
                // sentinel so no value can be mistaken for a port.
                *raw_lport = -1;
                return 1;
        default:
                return -1;
        }
}

// c_so_acceptconn is the real sys/socket.h value of SO_ACCEPTCONN: only a
// socket in the listen state carries it.
static int c_so_acceptconn(void) { return SO_ACCEPTCONN; }

// c_af_inet / c_af_inet6 / c_ipproto_tcp are the real header constants
// for the INET listener contract.
static int c_af_inet(void)      { return AF_INET; }
static int c_af_inet6(void)     { return AF_INET6; }
static int c_ipproto_tcp(void)  { return IPPROTO_TCP; }

// c_proc_path resolves the image path through proc_pidpath (the libproc.h
// wrapper). Returns the path length (>0), 0 when the process has no
// resolvable path, or -1 with errno set.
static int c_proc_path(int pid, void *buf, int bytes) {
        errno = 0;
        return (int)proc_pidpath(pid, buf, (uint32_t)bytes);
}

// c_proc_args2 fetches KERN_PROCARGS2 for pid — the DOCUMENTED sysctl
// interface carrying the process's original exec arguments. Layout of a
// successful answer: [int32 argc][exec path, NUL-terminated, padded]
// [argv strings][env strings] — the FIRST NUL-terminated string after the
// argc field is the exec path (argv[0]). Returns the byte count written
// (0 < n <= bytes), or -1 with errno set.
// Run 45522548507 repair: this is the PATH-INDEPENDENT identity fallback
// for the actions/runner-images#14756 class — proc_pidpath answering
// ENOENT for a LIVE process whose image was unlinked while running. The
// kernel keeps argv[0] even when the image is unlinked, so the class the
// run evidence proved stays attributable without weakening a single
// fail-closed state: a corpse (ESRCH) still refuses, an uninspectable
// candidate still refuses.
static int c_proc_args2(int pid, void *buf, int bytes) {
        int mib[3];
        size_t size;

        mib[0] = CTL_KERN;
        mib[1] = KERN_PROCARGS2;
        mib[2] = pid;
        size = (size_t)bytes;
        errno = 0;
        if (sysctl(mib, 3, buf, &size, NULL, 0) != 0) {
                return -1;
        }
        if (size > (size_t)bytes || size < sizeof(int) + 2) {
                errno = EINVAL;
                return -1;
        }
        return (int)size;
}

// c_start_time fetches PROC_PIDTBSDINFO and returns the absolute epoch
// start identity (pbi_start_tvsec / pbi_start_tvusec) — the PID-reuse
// defense values, read through the real header structure. Return codes:
//   0  success (sec/usec filled);
//   1  proc_pidinfo answered SHORT without a kernel errno — the Go side
//      turns this into a typed error, never a fabricated timestamp;
//  -1  proc_pidinfo failed with errno set (ESRCH for a dead pid,
//      EPERM/EACCES for an uninspectable one).
static int c_start_time(int pid, long long *sec, long long *usec) {
        struct proc_bsdinfo bsd;
        memset(&bsd, 0, sizeof(bsd));
        errno = 0;
        int n = (int)proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &bsd, (int)sizeof(bsd));
        if (n == (int)sizeof(bsd)) {
                *sec  = (long long)bsd.pbi_start_tvsec;
                *usec = (long long)bsd.pbi_start_tvusec;
                return 0;
        }
        if (n < 0) {
                return -1;
        }
        errno = 0;
        return 1;
}

// NOTE (run 45323044820 repair): the errno = 0 reset above is load-bearing
// and now precedes EVERY libproc call in this prelude — see the CGO ERRNO
// PERSISTENCE note for the full contract and the failure it closed.
*/
import "C"

// darwinIdentityNative reports that this build links the real libproc
// bridge (the native-walk test contract applies; the CGO_ENABLED=0 and
// ios builds carry the typed-unsupported provider instead).
const darwinIdentityNative = true

// mapProcInfoErrno translates the libproc errno contract into the typed
// walk states. ESRCH means the candidate died mid-walk; EPERM and EACCES
// mean this caller may not inspect the candidate.
// The errno constants come from the stdlib syscall package (typed
// syscall.Errno): a bare C.ESRCH is an UNTYPED cgo constant and would
// never match the syscall.Errno cgo returns inside errors.Is.
func mapProcInfoErrno(err error) error {
	switch {
	case errors.Is(err, syscall.ESRCH):
		return errProcGone
	case errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return errProcAccessDenied
	default:
		return err
	}
}

// Run 45522548507 repair (defensive): the historical XNU PID_MAX (99999)
// hard upper-bound validation is RETIRED. The constant cannot be read
// from a public Apple SDK header (sys/limits.h is not shipped on macOS
// and PID_MAX lives in the XNU-private sys/proc_internal.h — run
// 44663205295 repair), and a hard-coded historical value turned ANY pid
// above it into a whole-walk truncation failure — an environment defect
// masquerading as a decode defect. The buffer growth cap (2^21 pids)
// stays the allocation bound; the kernel's real pid space is never
// guessed.
//
// Run 46131092469 repair (defensive, refined): the decode-wrong signal is
// now SHARPER than "a non-positive pid fails the walk". The hosted darwin
// lanes proved a pid 0 slot is a real kernel enumeration artifact (a
// process exiting between the kernel's count pass and its copy pass), so
// pid 0 slots are skipped and counted as walk-diag evidence
// (sanitizePIDList) while a NEGATIVE pid and a zeroed-slot majority still
// fail the walk typed — the fail-closed decode stance is preserved where
// the evidence says corruption, and relaxed exactly where the evidence
// says artifact.

// listAllPIDs returns every PID the kernel reports (PROC_ALL_PIDS) via
// the PRIMARY enumeration source (proc_listallpids — the proc_info
// LISTPIDS syscall). The buffer grows until the documented pid-count
// answer no longer fills it; every returned pid is validated, and an
// answer that cannot fit the documented contract fails typed instead of
// guessing. On a typed failure the walk falls back to the BSD sysctl
// KERN_PROC_ALL source (listAllPIDsSysctl) before giving up — see the
// ENUMERATION REDUNDANCY note in the C prelude.
//
// Run 46131092469 repair: the decoded list passes through the shared
// zeroed-slot policy (sanitizePIDList) — the hosted darwin lanes proved
// the kernel MAY answer a pid 0 slot (a process that exits between the
// kernel's count pass and its copy pass; a pid 0 at varying indices 449-468
// of ~450-470 entry tables failed EVERY attribution test on BOTH macOS
// architectures in run 46131092469). A zeroed slot is an enumeration
// artifact, not a decode failure; the second return value is the skipped
// count, the walk-diag evidence.
func listAllPIDs() ([]int32, int, error) {
	const initialPIDs = 8192
	const maxPIDs = 1 << 21 // 2,097,152 pids — far beyond any real process table

	pidSize := int(C.c_pid_t_size())
	capPIDs := initialPIDs

	for {
		buf := make([]byte, capPIDs*pidSize)

		n, err := C.c_list_all_pids(unsafe.Pointer(&buf[0]), C.int(capPIDs))
		runtime.KeepAlive(buf)

		if err != nil {
			return nil, 0, mapProcInfoErrno(err)
		}

		if n < 0 || int(n) > capPIDs {
			return nil, 0, fmt.Errorf("%w: proc_listallpids answered %d against a %d-pid buffer — the kernel answer does not fit the documented pid-count contract", errProcTruncated, n, capPIDs)
		}

		if int(n) < capPIDs {
			// Decode every slot through the real pid_t view, then apply the
			// shared zeroed-slot policy — the validation itself is pure Go
			// and pinned by TestSanitizePIDListPolicy in every darwin build.
			raw := make([]int32, int(n))

			for i := range raw {
				raw[i] = int32(C.c_pid_at(unsafe.Pointer(&buf[0]), C.int(i)))
				runtime.KeepAlive(buf)
			}

			return sanitizePIDList(raw)
		}

		if capPIDs >= maxPIDs {
			return nil, 0, fmt.Errorf("%w: the pid list exceeds the %d-pid walk cap", errProcTruncated, maxPIDs)
		}

		capPIDs *= 2
	}
}

// listAllPIDsSysctl is the SECOND enumeration source: the BSD sysctl
// KERN_PROC_ALL (the ps(1) path — a different kernel entry point from the
// proc_info LISTPIDS syscall). Same pid-count contract, same validation,
// same growth bound; kinfo_proc knowledge stays in C. The per-entry
// buffer bound (1024 bytes) exceeds the real kinfo_proc size on both
// darwin architectures, so the kernel write always fits its slot count.
//
// Run 46131092469 repair: the same sysctl call also fails TRANSIENTLY
// with ENOENT ("no such file or directory") when a process exits between
// the kernel's size pass and its copy pass — the second-source failure of
// the same run (the primary source failed on the zeroed slot at the same
// moment, so BOTH sources refused and the whole attribution family went
// unknown). A mid-copy mutation is not a kernel answer at all: the call
// is retried at the SAME buffer size, bounded, without sleeps, so the
// next attempt re-snapshots the table. ENOMEM keeps its grow contract.
func listAllPIDsSysctl() ([]int32, int, error) {
	const (
		initialPIDs      = 2048
		maxPIDs          = 1 << 14 // 16,384 entries — far beyond any real macOS process table
		entryBufSize     = 1024
		transientRetries = 4 // bounded re-snapshot attempts on ENOENT/ESRCH
	)

	capPIDs := initialPIDs
	transient := 0

	for {
		buf := make([]byte, capPIDs*entryBufSize)

		var needed C.size_t

		n, err := C.c_list_pids_sysctl(unsafe.Pointer(&buf[0]), C.int(capPIDs), &needed)
		runtime.KeepAlive(buf)

		if err != nil {
			var errno syscall.Errno

			if errors.As(err, &errno) {
				// ENOMEM carries the needed size — grow toward it, bounded.
				if errno == syscall.ENOMEM {
					if needed > 0 {
						if want := int(needed)/648 + 1; want > capPIDs {
							capPIDs = want
						}
					} else {
						capPIDs *= 2
					}

					if capPIDs > maxPIDs {
						return nil, 0, fmt.Errorf("%w: the sysctl KERN_PROC_ALL pid list exceeds the %d-entry walk cap", errProcTruncated, maxPIDs)
					}

					continue
				}

				// A mid-copy table mutation (ENOENT — the observed hosted
				// class; ESRCH — its kernel-semantic sibling): the answer is
				// discarded whole and the same call re-snapshots, bounded.
				// No sleeps: the retry is a fresh kernel call, not a wait.
				if errno == syscall.ENOENT || errno == syscall.ESRCH {
					transient++

					if transient <= transientRetries {
						continue
					}
				}
			}

			return nil, 0, mapProcInfoErrno(err)
		}

		// cgo answer type: C.int is a DISTINCT Go type — comparing or
		// ranging it directly against Go ints does not compile (run
		// 45716559459 root cause: the hosted darwin lanes failed exactly
		// on `n > capPIDs` and `i < n`). One explicit conversion here is
		// the whole contract: every use below is the Go-side count.
		count := int(n)

		if count < 0 || count > capPIDs {
			return nil, 0, fmt.Errorf("%w: sysctl KERN_PROC_ALL answered %d entries against a %d-entry buffer — the kernel answer does not fit the documented contract", errProcTruncated, count, capPIDs)
		}

		// Same shared policy as the primary source (run 46131092469
		// repair): zeroed slots are enumeration artifacts — skipped and
		// counted, never a typed failure; negative pids and a zeroed-slot
		// majority stay typed decode-corruption failures.
		raw := make([]int32, count)

		for i := range raw {
			raw[i] = int32(C.c_sysctl_pid_at(unsafe.Pointer(&buf[0]), C.int(i)))
			runtime.KeepAlive(buf)
		}

		return sanitizePIDList(raw)
	}
}

// listProcSocketFDs returns the socket-type descriptor numbers of pid via
// PROC_PIDLISTFDS. proc_pidinfo answers in BYTES (the documented
// contract); truncation grows the buffer and the cap fails typed.
func listProcSocketFDs(pid int32) ([]int32, error) {
	const initialBytes = 4096
	const maxBytes = 8 << 20 // 8 MiB of proc_fdinfo records

	recSize := int(C.c_proc_fdinfo_size())
	fdSocket := int(C.c_prox_fdtype_socket())

	size := initialBytes

	for {
		buf := make([]byte, size)

		n, err := C.c_list_fds(C.int(pid), unsafe.Pointer(&buf[0]), C.int(size))
		runtime.KeepAlive(buf)

		if err != nil {
			return nil, mapProcInfoErrno(err)
		}

		if n < 0 {
			return nil, fmt.Errorf("%w: PROC_PIDLISTFDS for pid %d returned %d", errProcTruncated, pid, n)
		}

		// Run 45287161747 repair: proc_pidinfo answers with the BYTE COUNT
		// IT NEEDS when the buffer is too small (the documented resize
		// contract). The old code failed the whole walk typed-truncated on
		// that answer, so one same-user process with more than 512 open
		// descriptors (a long-lived runner agent) aborted attribution for
		// the ENTIRE system. Grow and retry, bounded by the walk cap.
		if int(n) > size {
			if size >= maxBytes {
				return nil, fmt.Errorf("%w: the fd list of pid %d exceeds the %d-byte walk cap", errProcTruncated, pid, maxBytes)
			}

			grown := size * 2

			if int(n) > grown {
				grown = ((int(n) + recSize - 1) / recSize) * recSize
			}

			size = grown
			continue
		}

		full := int(n) == size

		if int(n)%recSize != 0 {
			return nil, fmt.Errorf("%w: PROC_PIDLISTFDS for pid %d returned %d bytes — not a whole proc_fdinfo record count", errProcTruncated, pid, n)
		}

		count := int(n) / recSize
		var sockets []int32

		for i := 0; i < count; i++ {
			fd := int(C.c_fd_at(unsafe.Pointer(&buf[0]), C.int(i)))
			fdtype := int(C.c_fdtype_at(unsafe.Pointer(&buf[0]), C.int(i)))
			runtime.KeepAlive(buf)

			// Semantic validation: descriptors and fd types live in the
			// documented kernel spaces; anything else means the record
			// decode is wrong — fail closed.
			if fd < 0 {
				return nil, fmt.Errorf("%w: PROC_PIDLISTFDS for pid %d returned descriptor %d at index %d", errProcTruncated, pid, fd, i)
			}

			if fdtype == fdSocket {
				sockets = append(sockets, int32(fd))
			}
		}

		if !full {
			return sockets, nil
		}

		if size >= maxBytes {
			return nil, fmt.Errorf("%w: the fd list of pid %d exceeds the %d-byte walk cap", errProcTruncated, pid, maxBytes)
		}

		size *= 2
	}
}

// socketRecord is the scalar projection of ONE PROC_PIDFDSOCKETINFO record
// the listener decision needs. The struct layout itself never leaves C.
// KindIsTCP is the typed gate produced by the C extractor: only a record
// whose soi_kind is the SDK's SOCKINFO_TCP is interpreted through the
// union at all — a non-TCP record's RawLPort is the -1 non-port sentinel
// and never a decoded port.
type socketRecord struct {
	Family    int32
	Protocol  int32
	Options   int32
	RawLPort  int32 // TCP-kind records: kernel network byte order in the low half; non-TCP kinds: -1 sentinel
	KindIsTCP bool  // soi_kind == SOCKINFO_TCP (the only kind whose union view is interpreted)
}

// readSocketFDInfo reads PROC_PIDFDSOCKETINFO for one descriptor through
// proc_pidfdinfo. A short or over-long answer is a typed error — never a
// partially-read record. The C extractor's status is enforced here: 0 =
// SOCKINFO_TCP record (union view interpreted), 1 = documented non-TCP
// kind (decoded, no union interpretation, RawLPort -1 sentinel), anything
// else = undocumented kind → typed fail-closed error (run 44835425398
// repair: an invalid kind is never turned into port zero or a guess).
func readSocketFDInfo(pid int32, fd int32) (socketRecord, error) {
	want := int(C.c_socket_fdinfo_size())
	buf := make([]byte, want)

	n, err := C.c_socket_fdinfo(C.int(pid), C.int(fd), unsafe.Pointer(&buf[0]), C.int(want))
	runtime.KeepAlive(buf)

	if err != nil {
		return socketRecord{}, mapProcInfoErrno(err)
	}

	if int(n) != want {
		return socketRecord{}, fmt.Errorf("%w: PROC_PIDFDSOCKETINFO for pid %d fd %d returned %d of %d bytes",
			errProcTruncated, pid, fd, n, want)
	}

	var (
		family   C.int
		protocol C.int
		options  C.int
		kind     C.int
		rawLPort C.int
	)

	status, err := C.c_socket_fields(unsafe.Pointer(&buf[0]), &family, &protocol, &options, &kind, &rawLPort)
	runtime.KeepAlive(buf)

	if err != nil {
		return socketRecord{}, mapProcInfoErrno(err)
	}

	switch {
	case status == 0:
		// SOCKINFO_TCP record: the only union view the walk interprets.
	case status == 1:
		// A documented non-TCP kind: decoded, never union-interpreted,
		// RawLPort carries the -1 non-port sentinel.
	default:
		return socketRecord{}, fmt.Errorf("%w: PROC_PIDFDSOCKETINFO for pid %d fd %d carries socket kind %d, outside every kind the installed SDK documents — the record is not interpretable and the walk fails closed",
			errSocketKindUndocumented, pid, fd, int(kind))
	}

	return socketRecord{
		Family:    int32(family),
		Protocol:  int32(protocol),
		Options:   int32(options),
		RawLPort:  int32(rawLPort),
		KindIsTCP: status == 0,
	}, nil
}

// isTCPListenerOn reports whether the socket record is an INET/INET6 TCP
// socket in the listening state (SO_ACCEPTCONN, the real sys/socket.h
// value) bound to the target port. The kind gate comes first: only a
// record the C extractor proved to be SOCKINFO_TCP may be considered at
// all — family/protocol/options alone never justify interpreting a record
// as TCP data (run 44835425398 repair).
func isTCPListenerOn(rec *socketRecord, port int) bool {
	if !rec.KindIsTCP {
		return false
	}

	if rec.Family != int32(C.c_af_inet()) && rec.Family != int32(C.c_af_inet6()) {
		return false
	}

	if rec.Protocol != int32(C.c_ipproto_tcp()) {
		return false
	}

	if rec.Options&int32(C.c_so_acceptconn()) == 0 {
		return false
	}

	return localPortOf(rec.RawLPort) == port
}

// listeningProcessImpl resolves the PID owning a listening TCP socket on
// 127.0.0.1:port (loopback contract of ListeningProcess) through the real
// Darwin fd walk: PROC_ALL_PIDS -> PROC_PIDLISTFDS -> PROC_PIDFDSOCKETINFO,
// then proc_pidpath for the executable identity. See the file header for
// the fail-closed states.
func listeningProcessImpl(port int) (int, string, bool, error) {
	// Run 45424141601 repair: the walk carries a bounded diagnostic so a
	// hosted failure NAMES its broken stage (enumeration, fd list, record
	// decode, or owner path) instead of an unattributable unknown — six
	// repair sessions guessed because the evidence never said which
	// kernel stage failed on the runner. Counts and typed classes only.
	diag := procWalkDiagnostic{
		ListErrors:   map[string]int{},
		RecordErrors: map[string]int{},
		PathErrors:   map[string]int{},
	}

	selfPID := int32(os.Getpid())

	// ENUMERATION REDUNDANCY: the primary source failing is a recorded
	// class and a fallback attempt, never a whole-walk fatal. Only when
	// BOTH sources refuse is the answer the typed unknown — with both
	// classes named and the diagnostic FRONT-LOADED so the consolidated
	// evidence channel's bounded message window carries the WHY.
	pids, skipped, err := listAllPIDs()
	if err != nil {
		diag.EnumerationError = errorClassOf(err)

		pids2, skipped2, err2 := listAllPIDsSysctl()
		if err2 != nil {
			return 0, "", false, fmt.Errorf("%w (walk-diag %s): darwin process enumeration failed on both sources: proc_listallpids: %v; sysctl KERN_PROC_ALL: %v",
				ErrPortOwnerUnknown, renderProcWalkDiagnostic(&diag), err, err2)
		}

		pids = pids2
		skipped = skipped2
	}

	diag.PIDs = len(pids)
	diag.SkippedZeroes = skipped

	sawInaccessible := false

	for _, pid := range pids {
		if pid <= 0 {
			continue
		}

		if pid == selfPID {
			diag.SelfPresent = true
		}

		fds, ferr := listProcSocketFDs(pid)
		if ferr != nil {
			switch {
			case errors.Is(ferr, errProcGone):
				// The candidate exited mid-walk — not an owner.
				diag.Gone++
				continue
			case errors.Is(ferr, errProcAccessDenied):
				// Something on this host cannot be inspected; remember
				// it so a proven-nothing answer stays honest.
				diag.AccessDenied++
				sawInaccessible = true
				continue
			default:
				// Run 45287161747 repair: ONE candidate's unreadable or
				// malformed descriptor list must not abort attribution for
				// the whole system. The walk records the honest inability
				// and continues; if a proven owner is found the answer is
				// exact, and if none is found the accumulated
				// inaccessibility keeps the final answer fail-closed
				// (ErrPortOwnerUnknown, never a guessed "nothing").
				recordDiagError(diag.ListErrors, ferr)
				sawInaccessible = true
				continue
			}
		}

		diag.CandidatesRead++

		if pid == selfPID {
			diag.SelfSocketFDs = len(fds)
		}

	fdLoop:
		for _, fd := range fds {
			rec, serr := readSocketFDInfo(pid, fd)
			if serr != nil {
				switch {
				case errors.Is(serr, errProcGone):
					// Process (or its descriptor table) went away —
					// it cannot be the owner we are proving.
					diag.Gone++
					break fdLoop
				case errors.Is(serr, errProcAccessDenied):
					diag.AccessDenied++
					sawInaccessible = true
					break fdLoop
				default:
					// Run 45424141601 repair: an uninterpretable RECORD
					// (undocumented socket kind, malformed answer) makes
					// only THIS descriptor unproven — the candidate's
					// REMAINING descriptors stay admissible evidence.
					// The previous per-candidate break blinded the walk
					// to every listening socket behind the first bad
					// record (descriptors come in ascending order), so
					// one exotic socket fd could hide the true owner of
					// the queried port. The final fail-closed answer is
					// preserved below.
					recordDiagError(diag.RecordErrors, serr)
					sawInaccessible = true
					continue
				}
			}

			if !isTCPListenerOn(&rec, port) {
				continue
			}

			exe, perr := processExePathImpl(int(pid))
			if perr != nil {
				// Run 45522548507 repair: a path failure on a LIVE
				// port-matched owner no longer ends the proof. The
				// runner-images#14756 class (proc_pidpath ENOENT for a
				// live process whose image was unlinked while running)
				// hits exactly the processes the walk must attribute:
				// the go test binary and its own re-exec'd children —
				// which is why the attribution family stayed red after
				// the ENOENT mapping landed (the mapping renamed the
				// class but the walk still refused). Identity is now
				// re-proven PATH-INDEPENDENTLY: the walk's own pid via
				// os.Executable (the kernel's launch path, unlink-proof)
				// and every other same-user candidate via KERN_PROCARGS2
				// argv[0] — the exact analog of the Linux walk's
				// /proc/<pid>/exe fallback. A corpse is still never
				// adopted, and an owner both probes refuse stays unproven
				// and recorded below — the fail-closed contract is
				// unchanged; the fallback only widens the admissible
				// EVIDENCE for a live candidate this caller could
				// already inspect (its fd list and socket record were
				// read successfully).
				if !errors.Is(perr, ErrProcessNotFound) {
					if exe2, ferr := fallbackOwnerExePath(int(pid), selfPID); ferr == nil {
						return int(pid), exe2, true, nil
					}
				}

				switch {
				case errors.Is(perr, ErrProcessNotFound):
					// The owner died between the socket read and the
					// path read — no adoption of a corpse.
					diag.Gone++
				case errors.Is(perr, ErrProcessPathUnresolvable):
					// Run 45424141601 repair: a LIVE owner whose image
					// path cannot be resolved (ENOENT class). The pid
					// alone is never identity, so the candidate stays
					// unproven — recorded, never guessed.
					recordDiagError(diag.PathErrors, perr)
					sawInaccessible = true
				case errors.Is(perr, errProcAccessDenied), errors.Is(perr, ErrProcessMetadataUnsupported):
					recordDiagError(diag.PathErrors, perr)
					sawInaccessible = true
				default:
					// Run 45287161747 repair: an unresolvable path on one
					// candidate leaves that candidate unproven without
					// poisoning the remaining candidates.
					recordDiagError(diag.PathErrors, perr)
					sawInaccessible = true
				}

				break fdLoop
			}

			return int(pid), exe, true, nil
		}
	}

	if sawInaccessible {
		return 0, "", false, fmt.Errorf("%w (walk-diag %s): port %d has listener candidates this process may not inspect on %s/%s",
			ErrPortOwnerUnknown, renderProcWalkDiagnostic(&diag), port, runtime.GOOS, runtime.GOARCH)
	}

	return 0, "", false, nil
}

// processExePathImpl resolves the image path via proc_pidpath (the
// libproc.h declaration — private interface, see the file header). Typed
// results: ErrProcessNotFound for a vanished or path-less pid,
// errProcAccessDenied for an uninspectable one.
func processExePathImpl(pid int) (string, error) {
	if pid <= 0 {
		return "", ErrProcessNotFound
	}

	pathSize := int(C.c_pathinfo_size())
	buf := make([]byte, pathSize)

	n, err := C.c_proc_path(C.int(pid), unsafe.Pointer(&buf[0]), C.int(pathSize))
	runtime.KeepAlive(buf)

	if err != nil {
		// Run 45086860202 repair: a vanished PID surfaces the PUBLIC
		// ErrProcessNotFound sentinel — exactly like processStartTimeImpl
		// already does — never the walk-internal errProcGone class.
		// TestListeningProcessDeadOwnerRefused pins the public contract
		// (errors.Is(err, ErrProcessNotFound)) and the native darwin suite
		// finally executed it here; the raw errno passthrough broke it.
		//
		// Run 45424141601 repair: ENOENT is now its own typed class. Apple
		// documents (and actions/runner-images#14756 demonstrates ON THE
		// HOSTED MACOS RUNNER IMAGES) that proc_pidpath answers ENOENT —
		// NOT ESRCH, NOT EPERM — for a LIVE process whose executable image
		// was unlinked while running; ENOENT therefore never means "the
		// process is gone" (a reaped pid answers ESRCH) and never falls
		// into the untyped default that made the recycled-incarnation
		// class fail the dead-owner contract loudly instead of describing
		// the NEW process honestly.
		switch mapped := mapProcInfoErrno(err); {
		case errors.Is(mapped, errProcGone):
			return "", ErrProcessNotFound
		case errors.Is(mapped, syscall.ENOENT):
			return "", fmt.Errorf("%w (pid %d): %v", ErrProcessPathUnresolvable, pid, mapped)
		case errors.Is(mapped, errProcAccessDenied):
			return "", fmt.Errorf("%w (pid %d): %v", ErrProcessMetadataUnsupported, pid, mapped)
		default:
			// mapped is a RAW kernel errno here (the gone/denied classes
			// are handled above): %w keeps the errno intact so the walk
			// diagnostic renders the stable errno-<name> class instead
			// of a truncated raw-text bucket (run 45424141601 pass 7).
			return "", fmt.Errorf("proc_pidpath for pid %d failed: %w", pid, mapped)
		}
	}

	if n < 0 {
		// proc_pidpath failed without a mapped errno class — fail closed.
		return "", fmt.Errorf("proc_pidpath for pid %d failed with no typed errno class", pid)
	}

	if n == 0 {
		// No resolvable image path: identity is NOT provable.
		return "", ErrProcessNotFound
	}

	end := int(n)
	if end > pathSize {
		end = pathSize
	}

	return string(buf[:end]), nil
}

// fallbackOwnerExePath is the path-INDEPENDENT identity fallback for a
// live port-matched owner whose proc_pidpath answer is unusable (the
// runner-images#14756 ENOENT class). Two sources, in order:
//
//  1. the walk's OWN pid: os.Executable (Go's _NSGetExecutablePath — the
//     kernel's recorded launch path, unlink-proof by construction);
//  2. any other same-user candidate: KERN_PROCARGS2 argv[0] — the same
//     interface the Linux walk's /proc/<pid>/exe fallback mirrors.
//
// The walk has ALREADY read this candidate's fd list and socket record
// through proc_pidinfo (same-user proof); the fallback only widens the
// admissible identity evidence. Every refusal stays typed and fail-closed.
func fallbackOwnerExePath(pid int, selfPID int32) (string, error) {
	if int32(pid) == selfPID {
		if exe, err := os.Executable(); err == nil && exe != "" {
			return exe, nil
		}
	}

	return processArgsExePathImpl(pid)
}

// processArgsExePathImpl resolves the exec path of pid through the
// documented KERN_PROCARGS2 sysctl (sys/sysctl.h — a PUBLIC interface,
// unlike the private libproc calls). The answer's layout is
// [int32 argc][exec path NUL-terminated][padding][argv][env]; the first
// NUL-terminated string after the argc field is the exec path. Typed
// failures exactly like processExePathImpl: a vanished pid is
// ErrProcessNotFound, an uninspectable one is ErrProcessMetadataUnsupported,
// everything else carries the raw errno for the diagnostic classes.
func processArgsExePathImpl(pid int) (string, error) {
	if pid <= 0 {
		return "", ErrProcessNotFound
	}

	// ARG_MAX-scale answer: the sysctl writes argc + exec path + argv +
	// env, and a hosted runner's environment alone can exceed 4 KiB.
	// The exec path sits at the FRONT of the answer, so the buffer only
	// needs to admit the whole sysctl write; one transient allocation on
	// a rare path is bounded and never retained.
	buf := make([]byte, 1<<20)

	n, err := C.c_proc_args2(C.int(pid), unsafe.Pointer(&buf[0]), C.int(len(buf)))
	runtime.KeepAlive(buf)

	if err != nil {
		switch mapped := mapProcInfoErrno(err); {
		case errors.Is(mapped, errProcGone):
			return "", ErrProcessNotFound
		case errors.Is(mapped, errProcAccessDenied):
			return "", fmt.Errorf("%w (pid %d): %v", ErrProcessMetadataUnsupported, pid, mapped)
		default:
			// Same %w contract as processExePathImpl: the raw errno
			// stays errors.As/Is-visible for the typed classes.
			return "", fmt.Errorf("KERN_PROCARGS2 for pid %d failed: %w", pid, mapped)
		}
	}

	if n <= 0 || int(n) > len(buf) {
		return "", fmt.Errorf("KERN_PROCARGS2 for pid %d returned %d bytes — outside the documented byte-count contract", pid, n)
	}

	data := buf[:int(n)]

	if len(data) < 5 {
		return "", fmt.Errorf("KERN_PROCARGS2 for pid %d answered %d bytes — too small to carry argc and the exec path", pid, n)
	}

	// argc is a little-endian int32 on both darwin architectures; it is
	// parsed only as a sanity signal, never trusted as identity.
	argc := int(uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24)

	if argc <= 0 {
		return "", fmt.Errorf("KERN_PROCARGS2 for pid %d carries argc %d — the answer does not describe an exec", pid, argc)
	}

	rest := data[4:]
	end := bytes.IndexByte(rest, 0)
	if end <= 0 {
		return "", fmt.Errorf("KERN_PROCARGS2 for pid %d carries no exec path string", pid)
	}

	return string(rest[:end]), nil
}

// processStartTimeImpl on darwin: PROC_PIDTBSDINFO (proc_pidinfo) carries
// pbi_start_tvsec/pbi_start_tvusec — the absolute epoch start time of the
// process incarnation (run 44457547289 §1.3.a item 2: PID-reuse defense
// needs the real start identity, not a name). The answer is typed:
//   - a vanished PID is ErrProcessNotFound;
//   - an uninspectable PID is a typed denied error — callers see "unknown",
//     never a fabricated timestamp (run 44306343338 repair §4.7);
//   - ENOENT is the typed path-unresolvable class (run 45522548507 repair:
//     the start-time probe can observe the same runner-image anomaly class
//     as proc_pidpath, and TestListeningProcessDeadOwnerRefused's recycled-
//     incarnation policy explicitly anticipates this sentinel here — the
//     untyped default made that branch unreachable and the test fail loudly).
//
// Run 46175462800 repair: a SHORT non-negative answer (0 < n < sizeof)
// with a cleared errno is the kernel's degenerate mid-reap/mid-recycle
// answer — observed on BOTH hosted darwin lanes for a just-reaped probe
// pid ("returned 1 of 136 bytes"). PROC_PIDTBSDINFO is a fixed-size
// flavor: a live inspectable process always answers the full structure,
// so a short answer carries NO start identity and describes no inspectable
// incarnation. The honest typed class is ErrProcessNotFound — never a
// fabricated timestamp and never the previous UNTYPED error that broke
// the dead-owner contract (TestListeningProcessDeadOwnerRefused pins it).
func processStartTimeImpl(pid int) (time.Time, error) {
	if pid <= 0 {
		return time.Time{}, ErrProcessNotFound
	}

	var (
		sec  C.longlong
		usec C.longlong
	)

	ret, err := C.c_start_time(C.int(pid), &sec, &usec)
	if err != nil {
		// Map the RAW kernel errno first — the typed sentinels are only
		// produced by mapProcInfoErrno, never by the cgo call itself.
		switch mapped := mapProcInfoErrno(err); {
		case errors.Is(mapped, errProcGone):
			return time.Time{}, ErrProcessNotFound
		case errors.Is(mapped, syscall.ENOENT):
			return time.Time{}, fmt.Errorf("%w (pid %d): %v", ErrProcessPathUnresolvable, pid, mapped)
		case errors.Is(mapped, errProcAccessDenied):
			return time.Time{}, fmt.Errorf("%w (pid %d): %v", ErrProcessMetadataUnsupported, pid, mapped)
		default:
			// Same %w contract as processExePathImpl: the raw errno stays
			// errors.As/Is-visible for the typed diagnostic classes.
			return time.Time{}, fmt.Errorf("darwin start-time probe for pid %d failed: %w", pid, mapped)
		}
	}

	if ret != 0 {
		// A short PROC_PIDTBSDINFO answer carries NO start identity —
		// the typed not-found class (run 46175462800 repair).
		return time.Time{}, fmt.Errorf("%w (pid %d): short PROC_PIDTBSDINFO answer %d of %d bytes — no start identity answerable", ErrProcessNotFound, pid, ret, int(C.c_bsdinfo_size()))
	}

	return time.Unix(int64(sec), int64(usec)*1_000).UTC(), nil
}
