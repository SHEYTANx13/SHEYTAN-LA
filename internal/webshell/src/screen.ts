// SHEYTAN-LA adaptive web shell — TypeScript source layer (the UI-LA-01
// blueprint §07: incremental strict-TS migration, compiled at BUILD TIME
// to the embedded assets; no runtime Node, no CDN, no new framework).
//
// screen.ts — the Screen Adaptation System ("system read mechanism"):
// the ONE module that READS the real presentation environment and
// publishes it to the rest of the shell as observable state. It reads —
// never guesses: the viewport band, orientation, pointer kind, hover
// capability, reduced-motion / contrast / color-scheme preferences, the
// device pixel ratio and the on-screen keyboard height all come from
// the live media queries / viewport APIs of the actual WebView — and it
// re-reads on every change (resize, rotate, dock, keyboard, settings).
//
// Consumers:
//   - CSS: the <html> element carries data-screen / data-orientation /
//     data-pointer / data-hover / data-motion / data-contrast /
//     data-scheme / data-keyboard attributes (css/adaptive.css styles
//     from them); every .view section carries data-csize — the band ITS
//     OWN container resolves to, so a tab recomposes by the space it
//     actually has, not by the window width alone.
//   - JS/TS: every change dispatches the `sheytan:screen` CustomEvent on
//     document with a typed detail (scene hosts re-render on demand;
//     nothing polls for layout changes).
//
// The bands ARE the shared 600 / 900 / 1280 CSS-px classification of
// webshell.ResolveClass (internal/webshell/webshell.go) — one width
// classification across every surface, pinned by the webshell contract
// suite, which fails the build if this file and the Go authority drift.
// Nothing here persists anything: presentation preferences stay owned
// by Settings → Appearance (the UI contract's persistence boundary).

export type ScreenClass = "compact" | "medium" | "expanded" | "wide";
export type Orientation = "portrait" | "landscape";

/** One shell event published on every adaptation change. */
export interface ScreenState {
  /** The shared viewport band (webshell.ResolveClass bands). */
  screen: ScreenClass;
  orientation: Orientation;
  /** Coarse (touch) vs fine (mouse/pen) primary pointer. */
  pointer: "coarse" | "fine";
  /** Whether the environment has a hover-capable pointer at all. */
  hover: "hover" | "none";
  /** Reduced-motion contract: "reduce" disables decorative motion. */
  motion: "full" | "reduce";
  contrast: "normal" | "more";
  scheme: "dark" | "light";
  /** On-screen keyboard estimate: open only above the 96px threshold. */
  keyboard: "open" | "closed";
  /** Device pixel ratio, capped bucket for scene-resolution tiers. */
  dpr: number;
  /** Live viewport size in CSS px at the time of the event. */
  width: number;
  height: number;
}

/** The shared bands — MUST mirror webshell.go (contract-pinned). */
const BAND_MEDIUM = 600;
const BAND_EXPANDED = 900;
const BAND_WIDE = 1280;

/** Keyboard-open threshold: smaller viewports hide real content. */
const KEYBOARD_THRESHOLD = 96;

export function resolveClass(widthCSS: number): ScreenClass {
  if (widthCSS < BAND_MEDIUM) return "compact";
  if (widthCSS < BAND_EXPANDED) return "medium";
  if (widthCSS < BAND_WIDE) return "expanded";
  return "wide";
}

interface MediaQueryLike {
  matches: boolean;
  addEventListener?: (
    type: "change",
    listener: () => void
  ) => void;
}

type MQLProvider = (query: string) => MediaQueryLike;

/** Constructor-injected environment so the logic stays testable. */
export interface ScreenWatchOptions {
  doc?: Document;
  win?: Window;
  /** Media-query factory (defaults to window.matchMedia). */
  mql?: MQLProvider;
  /** The element that carries the data-* attributes (defaults <html>). */
  root?: HTMLElement;
}

export class ScreenWatch {
  private readonly doc: Document;
  private readonly win: Window;
  private readonly mql: MQLProvider;
  private readonly root: HTMLElement;
  private sections: ResizeObserver | null = null;
  private frame = 0;
  private last: ScreenState | null = null;

  constructor(options: ScreenWatchOptions = {}) {
    this.doc = options.doc ?? document;
    this.win = options.win ?? window;
    this.mql =
      options.mql ??
      ((query: string) => this.win.matchMedia(query));
    this.root = options.root ?? this.doc.documentElement;

    this.publish();
    this.observeSections();

    // The reads are LIVE: any environment change re-publishes. rAF
    // coalesces bursts (resize storms, rotation, keyboard slide) into
    // one publish per frame; nothing here schedules a permanent loop.
    this.win.addEventListener("resize", () => this.schedule(), { passive: true });
    this.win.addEventListener("orientationchange", () => this.schedule(), { passive: true });
    const vv = this.win.visualViewport;
    if (vv) {
      vv.addEventListener("resize", () => this.schedule(), { passive: true });
      vv.addEventListener("scroll", () => this.schedule(), { passive: true });
    }
    for (const query of this.queries()) {
      const mq = this.mql(query);
      mq.addEventListener?.("change", () => this.schedule());
    }
    // View activations re-arm the per-section observers (a section that
    // just became visible can report a fresh container width).
    this.doc.addEventListener("sheytan:view", () => this.schedule());
  }

  /** The preference/pointer media queries the system reads. */
  private queries(): string[] {
    return [
      "(pointer: coarse)",
      "(hover: none)",
      "(prefers-reduced-motion: reduce)",
      "(prefers-contrast: more)",
      "(prefers-color-scheme: light)",
    ];
  }

  /** Read the live environment into a typed state (no guessing). */
  private read(): ScreenState {
    const width = this.win.innerWidth;
    const height = this.win.innerHeight;
    const vv = this.win.visualViewport;
    let keyboardGap = 0;
    if (vv) keyboardGap = Math.max(0, height - (vv.height + vv.offsetTop));
    const dprRaw = this.win.devicePixelRatio;
    const dpr = Number.isFinite(dprRaw) && dprRaw > 0 ? Math.round(dprRaw * 100) / 100 : 1;

    return {
      screen: resolveClass(width),
      orientation: width >= height ? "landscape" : "portrait",
      pointer: this.mql("(pointer: coarse)").matches ? "coarse" : "fine",
      hover: this.mql("(hover: none)").matches ? "none" : "hover",
      motion: this.mql("(prefers-reduced-motion: reduce)").matches ? "reduce" : "full",
      contrast: this.mql("(prefers-contrast: more)").matches ? "more" : "normal",
      scheme: this.mql("(prefers-color-scheme: light)").matches ? "light" : "dark",
      keyboard: keyboardGap > KEYBOARD_THRESHOLD ? "open" : "closed",
      dpr,
      width,
      height,
    };
  }

  /** Publish: attributes + custom properties + one shell event. */
  private publish(): void {
    const st = this.read();

    const prev = this.last;
    this.last = st;

    const set = (name: string, value: string): void => {
      if (this.root.dataset[name] !== value) this.root.dataset[name] = value;
    };
    set("screen", st.screen);
    set("orientation", st.orientation);
    set("pointer", st.pointer);
    set("hover", st.hover);
    set("motion", st.motion);
    set("contrast", st.contrast);
    set("scheme", st.scheme);
    set("keyboard", st.keyboard);
    set("dpr", st.dpr >= 2 ? "high" : "low");

    // Live viewport height for keyboard-aware surfaces (the CSS dvh
    // units are the base; this covers WebViews with quirky dvh support).
    this.root.style.setProperty("--sheytan-vvh", st.height + "px");
    const vv = this.win.visualViewport;
    const gap = vv ? Math.max(0, st.height - (vv.height + vv.offsetTop)) : 0;
    this.root.style.setProperty("--sheytan-kb", gap + "px");

    // The per-tab container band: every VISIBLE .view section gets
    // data-csize from the width IT actually has — the "all tabs and
    // screen sizes" contract. A narrow window marks every visible
    // section compact; a wide window marks a narrow panel compact even
    // while the window itself is wide.
    for (const section of this.doc.querySelectorAll<HTMLElement>(".view")) {
      if (section.hidden) continue;
      const w = section.getBoundingClientRect().width;
      section.dataset.csize = resolveClass(Math.round(w));
    }

    if (!prev || this.changed(prev, st)) {
      this.doc.dispatchEvent(
        new CustomEvent<ScreenState>("sheytan:screen", { detail: st })
      );
    }
  }

  private changed(a: ScreenState, b: ScreenState): boolean {
    return (
      a.screen !== b.screen ||
      a.orientation !== b.orientation ||
      a.pointer !== b.pointer ||
      a.hover !== b.hover ||
      a.motion !== b.motion ||
      a.contrast !== b.contrast ||
      a.scheme !== b.scheme ||
      a.keyboard !== b.keyboard ||
      a.dpr !== b.dpr
    );
  }

  private schedule(): void {
    if (this.frame) return;
    this.frame = this.win.requestAnimationFrame(() => {
      this.frame = 0;
      this.publish();
    });
  }

  /**
   * Per-section container observation: data-csize refreshes whenever a
   * VISIBLE section's box actually changes (split pane, rail collapse,
   * window resize, rotation). Hidden sections are skipped — an
   * unmounted tab has no box to read.
   */
  private observeSections(): void {
    if (typeof ResizeObserver !== "function") return;
    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        const el = entry.target as HTMLElement;
        if (el.hidden) continue;
        el.dataset.csize = resolveClass(Math.round(entry.contentRect.width));
      }
    });
    this.sections = ro;
    for (const section of this.doc.querySelectorAll<HTMLElement>(".view")) {
      ro.observe(section);
    }
    // Sections added later (never in the current shell, but the shell
    // must not silently stop tracking if that changes).
    const mo = new MutationObserver(() => {
      for (const section of this.doc.querySelectorAll<HTMLElement>(".view")) {
        ro.observe(section);
      }
    });
    mo.observe(this.doc.body, { childList: true, subtree: false });
  }

  /** Release observers and listeners (used by shell tests/dispose). */
  dispose(): void {
    this.sections?.disconnect();
    if (this.frame) this.win.cancelAnimationFrame(this.frame);
    this.frame = 0;
  }
}

// Boot: module scripts run after the DOM is parsed (defer semantics).
if (document.documentElement.dataset.screenWatch !== "on") {
  document.documentElement.dataset.screenWatch = "on";
  new ScreenWatch();
}
