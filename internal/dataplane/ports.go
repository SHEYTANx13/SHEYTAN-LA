package dataplane

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ErrAlreadyExists identifies a record that conflicts with an existing
// one (same workspace identity or name in the tenant).
var ErrAlreadyExists = fmt.Errorf("dataplane: already exists")

// The catalog ports below are the Phase-1 contract the SQL-backed store
// (blueprint §5 schema) will implement after the multi-target driver gate
// passes [R05]. The in-memory Store in this file is the reference
// implementation: it pins the intended semantics — immutable revisions,
// tenant/workspace-scoped reads, typed sentinel errors — for the contract
// tests, and it is the shape the future SQLite store must preserve.
//
// Tenant scoping note: the MVP is single-process local-first, so sources
// and documents resolve their workspace through an explicit tenant on
// every write; reads are workspace-scoped. Nothing in this package ever
// deduplicates or shares records across tenants.

// Workspace is a tenant-scoped container for company data.
type Workspace struct {
	ID        string
	TenantID  string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SourceMode distinguishes LINKED (index in place, never copied) from
// MANAGED (streamed into the object store). The mode is chosen at source
// creation and never silently converted (blueprint §4).
type SourceMode string

const (
	SourceLinked  SourceMode = "linked"
	SourceManaged SourceMode = "managed"
)

// Source is a connector-owned root feeding documents into a workspace.
type Source struct {
	ID          string
	TenantID    string
	WorkspaceID string
	Connector   string
	Mode        SourceMode
	// RootRef is the connector's stable reference (e.g. an approved
	// folder root). It is connector-identity, never a raw user path.
	RootRef   string
	State     string
	CreatedAt time.Time
}

// Document is a logical document with a monotonically increasing,
// immutable revision history.
type Document struct {
	ID              string
	TenantID        string
	WorkspaceID     string
	SourceID        string
	Name            string
	MediaType       string
	SizeBytes       int64
	CurrentRevision int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DocumentVersion is one immutable revision of a document. SHA256 is the
// content identity of the revision inside the workspace scope's object
// store; ObjectID is the store key for the original bytes.
type DocumentVersion struct {
	DocumentID       string
	Revision         int64
	ObjectID         ObjectID
	SHA256           string
	SizeBytes        int64
	ExtractorVersion string
	CreatedAt        time.Time
}

// WorkspaceStore owns workspace records.
type WorkspaceStore interface {
	CreateWorkspace(ctx context.Context, w Workspace) (Workspace, error)
	GetWorkspace(ctx context.Context, tenantID, id string) (Workspace, error)
	ListWorkspaces(ctx context.Context, tenantID string) ([]Workspace, error)
}

// SourceStore owns source records.
type SourceStore interface {
	CreateSource(ctx context.Context, s Source) (Source, error)
	GetSource(ctx context.Context, tenantID, id string) (Source, error)
	ListSources(ctx context.Context, workspaceID string) ([]Source, error)
}

// DocumentStore owns documents and their immutable revision history.
type DocumentStore interface {
	CreateDocument(ctx context.Context, d Document) (Document, error)
	GetDocument(ctx context.Context, id string) (Document, error)
	ListDocuments(ctx context.Context, workspaceID string) ([]Document, error)
	// AddVersion appends a new immutable revision; the store assigns the
	// revision number (current+1).
	AddVersion(ctx context.Context, documentID string, v DocumentVersion) (DocumentVersion, error)
	Versions(ctx context.Context, documentID string) ([]DocumentVersion, error)
}

// Catalog is the composition the runtime will own: one authority for
// workspaces, sources and documents per data root.
type Catalog interface {
	WorkspaceStore
	SourceStore
	DocumentStore
}

// Store is the reference in-memory Catalog. It is safe for concurrent
// use and is intended for contract tests and as the semantic reference
// for the future SQL implementation — not as a durable store.
type Store struct {
	mu sync.Mutex

	workspaces map[string]Workspace // key: tenantID + "/" + id
	sources    map[string]Source    // key: tenantID + "/" + id
	documents  map[string]Document  // key: document ID (store-assigned)
	versions   map[string][]DocumentVersion

	nextSourceID   int
	nextDocumentID int
	now            func() time.Time
}

// NewStore returns an empty in-memory Catalog.
func NewStore() *Store {
	return &Store{
		workspaces: map[string]Workspace{},
		sources:    map[string]Source{},
		documents:  map[string]Document{},
		versions:   map[string][]DocumentVersion{},
		now:        time.Now,
	}
}

// SetClockForTest overrides the clock (tests only).
func (s *Store) SetClockForTest(now func() time.Time) { s.now = now }

func scopeKey(tenantID, id string) string {
	tenant := tenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	return tenant + "/" + id
}

// CreateWorkspace registers a workspace. The ID must satisfy the slug
// contract; both the ID and the display name are unique per tenant.
func (s *Store) CreateWorkspace(_ context.Context, w Workspace) (Workspace, error) {
	if !slugPattern.MatchString(w.ID) {
		return Workspace{}, fmt.Errorf("%w: workspace id %q", ErrInvalid, w.ID)
	}
	tenant := w.TenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	if tenant != DefaultTenantID && !slugPattern.MatchString(tenant) {
		return Workspace{}, fmt.Errorf("%w: tenant id %q", ErrInvalid, w.TenantID)
	}
	if w.Name == "" {
		return Workspace{}, fmt.Errorf("%w: workspace name is empty", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scopeKey(tenant, w.ID)
	if _, exists := s.workspaces[key]; exists {
		return Workspace{}, ErrAlreadyExists
	}
	for _, existing := range s.workspaces {
		if existing.TenantID == tenant && existing.Name == w.Name {
			return Workspace{}, ErrAlreadyExists
		}
	}
	now := s.now().UTC()
	w.TenantID, w.CreatedAt, w.UpdatedAt = tenant, now, now
	s.workspaces[key] = w
	return w, nil
}

// GetWorkspace returns one workspace within the tenant.
func (s *Store) GetWorkspace(_ context.Context, tenantID, id string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.workspaces[scopeKey(tenantID, id)]
	if !ok {
		return Workspace{}, ErrNotFound
	}
	return w, nil
}

// ListWorkspaces returns the tenant's workspaces ordered by name.
func (s *Store) ListWorkspaces(_ context.Context, tenantID string) ([]Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tenant := tenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	var out []Workspace
	for _, w := range s.workspaces {
		if w.TenantID == tenant {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// CreateSource registers a source for an existing workspace.
func (s *Store) CreateSource(_ context.Context, src Source) (Source, error) {
	if !slugPattern.MatchString(src.ID) {
		return Source{}, fmt.Errorf("%w: source id %q", ErrInvalid, src.ID)
	}
	if src.WorkspaceID == "" || src.Connector == "" {
		return Source{}, fmt.Errorf("%w: source needs a workspace and a connector", ErrInvalid)
	}
	if src.Mode == "" {
		src.Mode = SourceLinked
	}
	if src.Mode != SourceLinked && src.Mode != SourceManaged {
		return Source{}, fmt.Errorf("%w: source mode %q", ErrInvalid, src.Mode)
	}
	tenant := src.TenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.workspaces[scopeKey(tenant, src.WorkspaceID)]; !ok {
		return Source{}, ErrNotFound
	}
	if _, exists := s.sources[scopeKey(tenant, src.ID)]; exists {
		return Source{}, ErrAlreadyExists
	}
	now := s.now().UTC()
	src.TenantID, src.CreatedAt = tenant, now
	if src.State == "" {
		src.State = "ready"
	}
	s.sources[scopeKey(tenant, src.ID)] = src
	return src, nil
}

// GetSource returns one source within the tenant.
func (s *Store) GetSource(_ context.Context, tenantID, id string) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.sources[scopeKey(tenantID, id)]
	if !ok {
		return Source{}, ErrNotFound
	}
	return src, nil
}

// ListSources returns the workspace's sources ordered by ID.
func (s *Store) ListSources(_ context.Context, workspaceID string) ([]Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Source
	for _, src := range s.sources {
		if src.WorkspaceID == workspaceID {
			out = append(out, src)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// CreateDocument registers a logical document at revision 0. Revisions
// are appended with AddVersion. The document ID is store-assigned.
func (s *Store) CreateDocument(_ context.Context, d Document) (Document, error) {
	if d.WorkspaceID == "" {
		return Document{}, fmt.Errorf("%w: document needs a workspace", ErrInvalid)
	}
	if d.Name == "" {
		return Document{}, fmt.Errorf("%w: document name is empty", ErrInvalid)
	}
	tenant := d.TenantID
	if tenant == "" {
		tenant = DefaultTenantID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.workspaces[scopeKey(tenant, d.WorkspaceID)]; !ok {
		return Document{}, ErrNotFound
	}
	s.nextDocumentID++
	d.ID = fmt.Sprintf("doc-%06d", s.nextDocumentID)
	now := s.now().UTC()
	d.TenantID, d.CreatedAt, d.UpdatedAt, d.CurrentRevision = tenant, now, now, 0
	s.documents[d.ID] = d
	s.versions[d.ID] = nil
	return d, nil
}

// GetDocument returns one document.
func (s *Store) GetDocument(_ context.Context, id string) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.documents[id]
	if !ok {
		return Document{}, ErrNotFound
	}
	return d, nil
}

// ListDocuments returns the workspace's documents ordered by ID.
func (s *Store) ListDocuments(_ context.Context, workspaceID string) ([]Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Document
	for _, d := range s.documents {
		if d.WorkspaceID == workspaceID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// AddVersion appends an immutable revision and advances the document's
// current revision. The caller supplies the content identity (digest,
// object id, size); the store assigns the revision number.
func (s *Store) AddVersion(_ context.Context, documentID string, v DocumentVersion) (DocumentVersion, error) {
	if !digestPattern.MatchString(v.SHA256) || !digestPattern.MatchString(string(v.ObjectID)) {
		return DocumentVersion{}, fmt.Errorf("%w: version needs a sha256 digest and its object id", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.documents[documentID]
	if !ok {
		return DocumentVersion{}, ErrNotFound
	}
	v.DocumentID = documentID
	v.Revision = d.CurrentRevision + 1
	v.CreatedAt = s.now().UTC()
	s.versions[documentID] = append(s.versions[documentID], v)
	d.CurrentRevision = v.Revision
	d.SizeBytes = v.SizeBytes
	d.UpdatedAt = v.CreatedAt
	s.documents[documentID] = d
	return v, nil
}

// Versions returns the full immutable revision history, oldest first.
func (s *Store) Versions(_ context.Context, documentID string) ([]DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hist, ok := s.versions[documentID]
	if !ok {
		return nil, ErrNotFound
	}
	out := make([]DocumentVersion, len(hist))
	copy(out, hist)
	return out, nil
}
