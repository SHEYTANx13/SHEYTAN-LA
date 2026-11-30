package dataplane

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The catalog contract tests: they pin the semantics the future SQL
// store must preserve (immutable revisions, tenant/workspace scoping,
// typed sentinel errors).

var _ Catalog = (*Store)(nil) // compile-time: the reference store satisfies the ports

func newTestCatalog(t *testing.T) *Store {
	t.Helper()
	s := NewStore()
	base := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tick := 0
	s.SetClockForTest(func() time.Time {
		tick++
		return base.Add(time.Duration(tick) * time.Second)
	})
	return s
}

func TestStoreWorkspaceLifecycle(t *testing.T) {
	s := newTestCatalog(t)
	ctx := context.Background()

	w, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-main", Name: "Main"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.TenantID != DefaultTenantID {
		t.Fatalf("implicit tenant = %q, want %q", w.TenantID, DefaultTenantID)
	}

	got, err := s.GetWorkspace(ctx, "", "ws-main")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Main" {
		t.Fatalf("name = %q", got.Name)
	}

	// Duplicate ID and duplicate name are both rejected.
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-main", Name: "Other"}); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate id: err = %v, want ErrAlreadyExists", err)
	}
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-two", Name: "Main"}); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("duplicate name: err = %v, want ErrAlreadyExists", err)
	}
	// Identifiers outside the slug contract are rejected.
	for _, bad := range []string{"", "..", "../x", "UPPER"} {
		if _, err := s.CreateWorkspace(ctx, Workspace{ID: bad, Name: "n"}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("workspace id %q: err = %v, want ErrInvalid", bad, err)
		}
	}

	list, err := s.ListWorkspaces(ctx, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list = %d workspaces, want 1", len(list))
	}
}

func TestStoreTenantIsolation(t *testing.T) {
	s := newTestCatalog(t)
	ctx := context.Background()

	if _, err := s.CreateWorkspace(ctx, Workspace{TenantID: "acme", ID: "ws-main", Name: "Acme Main"}); err != nil {
		t.Fatalf("create acme: %v", err)
	}
	if _, err := s.CreateWorkspace(ctx, Workspace{TenantID: "beta", ID: "ws-main", Name: "Beta Main"}); err != nil {
		t.Fatalf("create beta: %v", err)
	}

	acme, err := s.GetWorkspace(ctx, "acme", "ws-main")
	if err != nil {
		t.Fatalf("get acme: %v", err)
	}
	if acme.Name != "Acme Main" {
		t.Fatalf("acme name = %q — records must not leak across tenants", acme.Name)
	}
	acmeList, err := s.ListWorkspaces(ctx, "acme")
	if err != nil || len(acmeList) != 1 || acmeList[0].Name != "Acme Main" {
		t.Fatalf("acme list = %v err = %v", acmeList, err)
	}
	betaList, _ := s.ListWorkspaces(ctx, "beta")
	if len(betaList) != 1 || betaList[0].Name != "Beta Main" {
		t.Fatalf("beta list = %v", betaList)
	}
}

func TestStoreSourceContract(t *testing.T) {
	s := newTestCatalog(t)
	ctx := context.Background()
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-main", Name: "Main"}); err != nil {
		t.Fatalf("workspace: %v", err)
	}

	linked, err := s.CreateSource(ctx, Source{ID: "src-folder", WorkspaceID: "ws-main", Connector: "filesystem", Mode: SourceLinked, RootRef: "root-ref-1"})
	if err != nil {
		t.Fatalf("linked source: %v", err)
	}
	if linked.Mode != SourceLinked {
		t.Fatalf("mode = %q", linked.Mode)
	}
	managed, err := s.CreateSource(ctx, Source{ID: "src-import", WorkspaceID: "ws-main", Connector: "upload"})
	if err != nil {
		t.Fatalf("source default mode: %v", err)
	}
	if managed.Mode != SourceLinked {
		t.Fatalf("default mode = %q, want linked (no silent managed copy)", managed.Mode)
	}
	if _, err := s.CreateSource(ctx, Source{ID: "src-bad", WorkspaceID: "ws-main", Connector: "x", Mode: "teleport"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad mode: err = %v, want ErrInvalid", err)
	}
	if _, err := s.CreateSource(ctx, Source{ID: "src-orphan", WorkspaceID: "missing", Connector: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown workspace: err = %v, want ErrNotFound", err)
	}
	sources, err := s.ListSources(ctx, "ws-main")
	if err != nil || len(sources) != 2 {
		t.Fatalf("list = %v err = %v", sources, err)
	}
}

func TestStoreDocumentRevisionsAreImmutable(t *testing.T) {
	s := newTestCatalog(t)
	ctx := context.Background()
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-main", Name: "Main"}); err != nil {
		t.Fatalf("workspace: %v", err)
	}
	doc, err := s.CreateDocument(ctx, Document{WorkspaceID: "ws-main", Name: "policy.pdf", MediaType: "application/pdf"})
	if err != nil {
		t.Fatalf("create document: %v", err)
	}
	if doc.CurrentRevision != 0 {
		t.Fatalf("fresh document revision = %d, want 0", doc.CurrentRevision)
	}

	v1, err := s.AddVersion(ctx, doc.ID, DocumentVersion{ObjectID: ObjectID(stringsRepeat("aa", 32)), SHA256: stringsRepeat("bb", 32), SizeBytes: 10})
	if err != nil {
		t.Fatalf("add v1: %v", err)
	}
	v2, err := s.AddVersion(ctx, doc.ID, DocumentVersion{ObjectID: ObjectID(stringsRepeat("cc", 32)), SHA256: stringsRepeat("dd", 32), SizeBytes: 20})
	if err != nil {
		t.Fatalf("add v2: %v", err)
	}
	if v1.Revision != 1 || v2.Revision != 2 {
		t.Fatalf("revisions = %d/%d, want 1/2 (monotonic, store-assigned)", v1.Revision, v2.Revision)
	}

	current, _ := s.GetDocument(ctx, doc.ID)
	if current.CurrentRevision != 2 || current.SizeBytes != 20 {
		t.Fatalf("current = rev %d size %d, want rev 2 size 20", current.CurrentRevision, current.SizeBytes)
	}

	hist, err := s.Versions(ctx, doc.ID)
	if err != nil {
		t.Fatalf("versions: %v", err)
	}
	if len(hist) != 2 || hist[0].Revision != 1 || hist[1].Revision != 2 {
		t.Fatalf("history = %+v", hist)
	}
	// History snapshots are copies: mutating the returned slice must not
	// corrupt the store's revision log.
	hist[0].SHA256 = "tampered"
	again, _ := s.Versions(ctx, doc.ID)
	if again[0].SHA256 == "tampered" {
		t.Fatal("revision history must be returned as copies")
	}

	if _, err := s.AddVersion(ctx, doc.ID, DocumentVersion{ObjectID: "x", SHA256: stringsRepeat("ee", 32)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("version without object id: err = %v, want ErrInvalid", err)
	}
	if _, err := s.Versions(ctx, "doc-999999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("versions of unknown doc: err = %v, want ErrNotFound", err)
	}
}

func TestStoreDocumentWorkspaceScoping(t *testing.T) {
	s := newTestCatalog(t)
	ctx := context.Background()
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-a", Name: "A"}); err != nil {
		t.Fatalf("workspace a: %v", err)
	}
	if _, err := s.CreateWorkspace(ctx, Workspace{ID: "ws-b", Name: "B"}); err != nil {
		t.Fatalf("workspace b: %v", err)
	}
	docA, err := s.CreateDocument(ctx, Document{WorkspaceID: "ws-a", Name: "a.txt"})
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	docsB, _ := s.ListDocuments(ctx, "ws-b")
	if len(docsB) != 0 {
		t.Fatalf("workspace B must not see A's documents, got %v", docsB)
	}
	if _, err := s.CreateDocument(ctx, Document{WorkspaceID: "missing", Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown workspace: err = %v, want ErrNotFound", err)
	}
	_ = docA
}

// stringsRepeat is a tiny helper keeping digest literals readable in the
// contract tests above.
func stringsRepeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}
