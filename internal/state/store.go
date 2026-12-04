// Package state is the durable, local ownership and admission boundary.
// No native effect may run before an operation has been journaled and claimed.
package state

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const SchemaVersion = 8

// Pre-release schema v8: fresh pilots only; older SQLite schemas are refused.
// The OAuth slice must be independently staged with a clean pilot database.
// Both tables and indexes are exact-fingerprinted; old S1 test DBs are refused,
// never silently migrated, adopted or deleted. Once deployed, schema changes
// will require reviewed migration and rollback.
var schemaDDL = append([]string{
	"CREATE TABLE schema_version (version INTEGER NOT NULL)",
	"CREATE TABLE credentials (id TEXT PRIMARY KEY, token_digest TEXT NOT NULL UNIQUE, expires_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL)",
	"CREATE TABLE owned_boxes (uuid TEXT PRIMARY KEY, project TEXT NOT NULL, name TEXT NOT NULL, incarnation TEXT NOT NULL, state TEXT NOT NULL, created_at INTEGER NOT NULL, deleted_by_operation_id TEXT NOT NULL DEFAULT '', deleted_at INTEGER NOT NULL DEFAULT 0, UNIQUE(project,name,incarnation))",
	"CREATE TABLE operations (id TEXT PRIMARY KEY, tracking_id TEXT NOT NULL, request_id TEXT NOT NULL, layer TEXT NOT NULL, actor_id TEXT NOT NULL, token_id TEXT NOT NULL, key_digest TEXT NOT NULL, action TEXT NOT NULL, intent_digest TEXT NOT NULL, safe_intent BLOB NOT NULL, work_ref TEXT NOT NULL DEFAULT '', agent_ref TEXT NOT NULL DEFAULT '', resource_key TEXT NOT NULL DEFAULT '', box_uuid TEXT NOT NULL, incarnation TEXT NOT NULL, native_operation_id TEXT NOT NULL DEFAULT '', state TEXT NOT NULL, error_class TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(layer,actor_id,key_digest))",
	"CREATE TABLE operation_events (seq INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL REFERENCES operations(id), at INTEGER NOT NULL, state TEXT NOT NULL, safe_detail TEXT NOT NULL DEFAULT '')",
	"CREATE TABLE recovery_audit (seq INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL REFERENCES operations(id), at INTEGER NOT NULL, reviewer TEXT NOT NULL, decision TEXT NOT NULL, evidence_digest TEXT NOT NULL)",
	"CREATE TABLE cursor_secrets (id INTEGER PRIMARY KEY CHECK(id=1), secret BLOB NOT NULL CHECK(length(secret)=32))",
	"CREATE TABLE exec_outputs (operation_id TEXT PRIMARY KEY REFERENCES operations(id), stdout_path TEXT NOT NULL DEFAULT '', stderr_path TEXT NOT NULL DEFAULT '', exit_code INTEGER, truncation INTEGER NOT NULL DEFAULT 0, observed_at INTEGER NOT NULL)",
	"CREATE TABLE exec_output_gc (operation_id TEXT NOT NULL REFERENCES operations(id), stream TEXT NOT NULL CHECK(stream IN ('stdout','stderr')), project TEXT NOT NULL, box_uuid TEXT NOT NULL, incarnation TEXT NOT NULL, name TEXT NOT NULL, native_operation_id TEXT NOT NULL, path TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('DELETE_SENT','EXPIRED','REVIEW_REQUIRED','REVIEWED_RELEASED')), claimed_at INTEGER NOT NULL, decided_at INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(operation_id,stream))",
	"CREATE TABLE exec_output_gc_audit (seq INTEGER PRIMARY KEY AUTOINCREMENT, operation_id TEXT NOT NULL, stream TEXT NOT NULL, at INTEGER NOT NULL, event TEXT NOT NULL CHECK(event IN ('BEFORE_DELETE','EXPIRED','REVIEW_REQUIRED','RECOVERED_UNCERTAIN','CHALLENGE_ISSUED','REVIEWED_RELEASED')), reviewer TEXT NOT NULL DEFAULT '', evidence_digest TEXT NOT NULL DEFAULT '', FOREIGN KEY(operation_id,stream) REFERENCES exec_output_gc(operation_id,stream))",
	"CREATE TABLE oauth_config (id INTEGER PRIMARY KEY CHECK(id=1), public_origin TEXT NOT NULL DEFAULT '', password_hash TEXT NOT NULL DEFAULT '', epoch INTEGER NOT NULL DEFAULT 1)",
	"CREATE TABLE oauth_clients (id TEXT PRIMARY KEY, name TEXT NOT NULL, redirects TEXT NOT NULL, created_at INTEGER NOT NULL)",
	"CREATE TABLE oauth_pending (digest TEXT PRIMARY KEY, client_id TEXT NOT NULL REFERENCES oauth_clients(id), redirect_uri TEXT NOT NULL, challenge TEXT NOT NULL, resource TEXT NOT NULL, state TEXT NOT NULL, expires_at INTEGER NOT NULL)",
	"CREATE TABLE oauth_codes (digest TEXT PRIMARY KEY, client_id TEXT NOT NULL REFERENCES oauth_clients(id), redirect_uri TEXT NOT NULL, challenge TEXT NOT NULL, resource TEXT NOT NULL, expires_at INTEGER NOT NULL)",
	"CREATE TABLE oauth_grants (id TEXT PRIMARY KEY, client_id TEXT NOT NULL REFERENCES oauth_clients(id), resource TEXT NOT NULL, epoch INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL)",
	"CREATE TABLE oauth_access (token_id TEXT PRIMARY KEY REFERENCES credentials(id), grant_id TEXT NOT NULL REFERENCES oauth_grants(id))",
	"CREATE TABLE oauth_refresh (digest TEXT PRIMARY KEY, grant_id TEXT NOT NULL REFERENCES oauth_grants(id), expires_at INTEGER NOT NULL)",
	"CREATE TABLE oauth_attempts (at INTEGER NOT NULL, kind TEXT NOT NULL)",
	"CREATE TABLE operation_resource_claims (operation_id TEXT NOT NULL REFERENCES operations(id), layer TEXT NOT NULL, resource_key TEXT NOT NULL, PRIMARY KEY(operation_id,resource_key))",
	"CREATE TABLE network_bindings (project TEXT NOT NULL, box_uuid TEXT NOT NULL, incarnation TEXT NOT NULL, nic TEXT NOT NULL, bridge TEXT NOT NULL, acl TEXT NOT NULL, mac TEXT NOT NULL, ipv4 TEXT NOT NULL, ipv6 TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('OBSERVED','PINNED','QUARANTINED','RELEASED')), observed_at INTEGER NOT NULL, PRIMARY KEY(project,box_uuid,incarnation,nic))",
	"CREATE TABLE network_address_fences (bridge TEXT NOT NULL, family TEXT NOT NULL CHECK(family IN ('ipv4','ipv6')), address TEXT NOT NULL, project TEXT NOT NULL, box_uuid TEXT NOT NULL, incarnation TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('RESERVED','QUARANTINED','RELEASED')), operation_id TEXT NOT NULL DEFAULT '', observed_at INTEGER NOT NULL, PRIMARY KEY(bridge,family,address))",
	"CREATE TABLE peer_grants (project TEXT NOT NULL, source_uuid TEXT NOT NULL, source_incarnation TEXT NOT NULL, target_uuid TEXT NOT NULL, target_incarnation TEXT NOT NULL, desired INTEGER NOT NULL CHECK(desired IN (0,1)), status TEXT NOT NULL CHECK(status IN ('PENDING','CONFIRMED','UNKNOWN','REVOKED')), source_ipv4 TEXT NOT NULL DEFAULT '', target_ipv4 TEXT NOT NULL DEFAULT '', source_ipv6 TEXT NOT NULL DEFAULT '', target_ipv6 TEXT NOT NULL DEFAULT '', acl_generation TEXT NOT NULL DEFAULT '', operation_id TEXT NOT NULL DEFAULT '', last_verified_operation_id TEXT REFERENCES operations(id), PRIMARY KEY(project,source_uuid,source_incarnation,target_uuid,target_incarnation))",
	"CREATE TABLE forward_claims (forward_id TEXT PRIMARY KEY, project TEXT NOT NULL, box_uuid TEXT NOT NULL, incarnation TEXT NOT NULL, native_device TEXT NOT NULL, protocol TEXT NOT NULL CHECK(protocol IN ('tcp','udp')), host_bind TEXT NOT NULL, host_port INTEGER NOT NULL CHECK(host_port BETWEEN 1 AND 65535), guest_port INTEGER NOT NULL CHECK(guest_port BETWEEN 1 AND 65535), guest_ip TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('PENDING','CONFIRMED','UNKNOWN','REVOKED')), operation_id TEXT NOT NULL DEFAULT '')",
}, transferSchemaDDL...)

var schemaIndexes = append([]string{
	"CREATE INDEX operations_layer_time ON operations(layer,created_at,id)",
	"CREATE INDEX operations_actor_time ON operations(layer,actor_id,created_at,id)",
	"CREATE INDEX operations_work_time ON operations(layer,work_ref,created_at,id)",
	"CREATE INDEX operations_agent_time ON operations(layer,agent_ref,created_at,id)",
	"CREATE INDEX operations_state_time ON operations(layer,state,created_at,id)",
	"CREATE INDEX operation_events_op_seq ON operation_events(operation_id,seq)",
	"CREATE INDEX recovery_audit_op_seq ON recovery_audit(operation_id,seq)",
	"CREATE INDEX operations_resource_claim ON operations(layer,resource_key,state)",
	"CREATE UNIQUE INDEX owned_active_name ON owned_boxes(project,name) WHERE state='OWNED'",
	"CREATE INDEX exec_output_gc_box_status ON exec_output_gc(project,box_uuid,state)",
	"CREATE INDEX oauth_pending_expiry ON oauth_pending(expires_at)",
	"CREATE INDEX oauth_codes_expiry ON oauth_codes(expires_at)",
	"CREATE INDEX oauth_access_grant ON oauth_access(grant_id)",
	"CREATE INDEX oauth_refresh_grant ON oauth_refresh(grant_id)",
	"CREATE INDEX oauth_attempts_kind_time ON oauth_attempts(kind,at)",
	"CREATE INDEX operation_resource_key_state ON operation_resource_claims(layer,resource_key)",
	"CREATE UNIQUE INDEX network_bindings_pinned_v4 ON network_bindings(bridge,ipv4) WHERE state='PINNED' AND ipv4!=''",
	"CREATE UNIQUE INDEX network_bindings_pinned_v6 ON network_bindings(bridge,ipv6) WHERE state='PINNED' AND ipv6!=''",
	"CREATE UNIQUE INDEX network_bindings_pinned_mac ON network_bindings(bridge,mac) WHERE state='PINNED' AND mac!=''",
	"CREATE INDEX network_address_fences_owner_state ON network_address_fences(project,box_uuid,state)",
	"CREATE INDEX peer_grants_target_state ON peer_grants(project,target_uuid,status)",
	"CREATE UNIQUE INDEX forward_claims_active_listener ON forward_claims(host_bind,protocol,host_port) WHERE state!='REVOKED'",
}, transferSchemaIndexes...)

var (
	ErrConflict       = errors.New("idempotency key conflicts with original intent")
	ErrNotFound       = errors.New("operation not found")
	ErrInvalid        = errors.New("invalid admission")
	ErrRevoked        = errors.New("actor credential revoked before dispatch")
	ErrState          = errors.New("invalid operation transition")
	ErrResourceLocked = errors.New("original unresolved resource claim is still locked")
)

type Store struct {
	db                *sql.DB
	execArchiveDir    string
	transferCleanupMu sync.Mutex
	artifactMu        sync.RWMutex // exclusive startup recovery barrier
	artifactLocksMu   sync.Mutex
	artifactLocks     map[string]*artifactLockEntry // only in-flight IDs
	artifactDirMu     sync.Mutex                    // serialize directory creation and parent fsync
	// auditReadOnly is set only by the validated existing-owner,
	// SQLite mode=ro / query_only root-side audit constructor.
	auditReadOnly  bool
	auditConnector *networkAuditConnector
}

// IsNetworkAuditReadOnly distinguishes a protected root witness handle from
// an ordinary writable service Store. It does not grant OS privileges.
func (s *Store) IsNetworkAuditReadOnly() bool {
	return s != nil && s.db != nil && s.auditReadOnly
}

type Token struct {
	ID string
	// ActorID is stable for an OAuth grant; ID is the individual access credential.
	// A manual Bearer token remains its own actor.
	ActorID string
	Expires time.Time
	Revoked bool
}

type Admission struct {
	Layer   string
	ActorID string
	TokenID string
	Key     string
	Action  string
	// SafeIntent must be a domain-approved, secret-free canonical JSON projection.
	// It is not an arbitrary raw MCP request or guest command.
	SafeIntent  []byte
	BoxUUID     string
	Incarnation string
	RequestID   string
	// ResourceKey is a typed, domain-constructed per-native-Box name lock, never
	// a caller-provided arbitrary SQL scope. It survives create before UUID exists.
	ResourceKey string
	// ResourceKeys are additional typed locks acquired atomically with admission.
	// Peer operations require both Boxes and the exact shared ACL.
	ResourceKeys        []string
	Transfer            *transferOriginal
	ForwardCreate       *ForwardCreateAdmission
	ForwardDeleteID     string
	CleanupDependencies bool // Typed internal Box Delete admission only.
	WorkRef             string
	AgentRef            string
}

type Receipt struct {
	// Public derived resource IDs are populated at the MCP response boundary;
	// these are not separate persisted ledger fields.
	CreatedAtNS       string              `json:"created_at_ns,omitempty"`
	UpdatedAtNS       string              `json:"updated_at_ns,omitempty"`
	Resources         []OperationResource `json:"resources,omitempty"`
	BoxID             string              `json:"box_id,omitempty"`
	ImageID           string              `json:"image_id,omitempty"`
	VolumeID          string              `json:"volume_id,omitempty"`
	SnapshotID        string              `json:"snapshot_id,omitempty"`
	BackupID          string              `json:"backup_id,omitempty"`
	ArtifactID        string              `json:"artifact_id,omitempty"`
	ID                string              `json:"operation_id"`
	TrackingID        string              `json:"tracking_id"`
	State             string              `json:"state"`
	NativeOperationID string              `json:"native_operation_id,omitempty"`
	Duplicate         bool                `json:"duplicate,omitempty"`
	WorkRef           string              `json:"work_ref,omitempty"`
	AgentRef          string              `json:"agent_ref,omitempty"`
	Action            string              `json:"action,omitempty"`
	BoxUUID           string              `json:"box_uuid,omitempty"`
	Incarnation       string              `json:"incarnation,omitempty"`
	ErrorClass        string              `json:"error_class,omitempty"`
	CreatedAt         int64               `json:"created_at,omitempty"`
	UpdatedAt         int64               `json:"updated_at,omitempty"`
	NextAction        NextAction          `json:"next_action"`
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func digest(s string) string          { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func DigestToken(token string) string { return digest(token) }

func Open(path string) (*Store, error) { return openStore(path, true) }

// OpenExistingRecovery uses SQLite mode=rw, not rwc; never creates a
// ledger or parent if the reviewed installation disappeared.
func OpenExistingRecovery(path string) (*Store, error) { return openStore(path, false) }
func openStore(path string, create bool) (*Store, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path ||
		strings.ContainsAny(path, "?\x00") {
		return nil, fmt.Errorf("absolute canonical literal database path required")
	}
	parent := filepath.Dir(path)
	if create {
		if err := os.MkdirAll(parent, 0700); err != nil {
			return nil, err
		}
	}
	// A private final parent alone is not enough: a symlink anywhere in the
	// ancestor path would permit two names for the same SQLite inode and two
	// independent .serve.lock files. Refuse aliases before opening the DB.
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	if physical != parent {
		return nil, fmt.Errorf("database parent path contains a symlink alias")
	}
	if st, err := os.Lstat(parent); err != nil {
		return nil, err
	} else if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("database parent must be a private real directory")
	}
	// Never follow a preexisting link into an unmanaged host file.
	flags := os.O_RDWR
	if st, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, ErrNotFound
		}
		flags |= os.O_CREATE | os.O_EXCL
	} else if err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("database path must be a private regular file, not a symlink")
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("database file permissions unsafe")
	}
	// Two hardlinked DB filenames have different adjacent serve-lock paths
	// but the same underlying SQLite inode; reject before init/recovery.
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 {
		return nil, fmt.Errorf("database hardlinks or unknown inode metadata refused")
	}
	dsn := "file:" + path + "?_busy_timeout=5000&_foreign_keys=on"
	if !create {
		dsn += "&mode=rw"
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, execArchiveDir: path + ".exec-archive"}
	if err := s.init(flags&os.O_EXCL != 0); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) ExecArchiveDir() string {
	if s == nil {
		return ""
	}
	return s.execArchiveDir
}
func (s *Store) Close() error {
	err := s.db.Close()
	if s.auditConnector != nil {
		return errors.Join(err, s.auditConnector.close())
	}
	return err
}

func (s *Store) validateExistingSchema() error {
	return s.validateExistingSchemaContext(context.Background())
}

func (s *Store) validateExistingSchemaContext(ctx context.Context) error {
	// Inspect existing files with read-only SQL BEFORE any journal mode,
	// DDL or migration: never modify a foreign/unversioned database.
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='schema_version'").Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("existing database missing version: refuse foreign adoption")
	}
	var version int
	if err := s.db.QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		return err
	}
	if version != SchemaVersion {
		return fmt.Errorf("unsupported schema %d (expected %d): pre-release database is incompatible; preserve unresolved original/UNKNOWN native operations, then recreate a fresh isolated controller environment with explicit reset approval; no automatic migration or deletion", version, SchemaVersion)
	}
	// A LIMIT 1 version read alone can hide a second conflicting migration
	// record. Never choose one history or adopt unknown application tables.
	var versionRows int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_version").Scan(&versionRows); err != nil {
		return err
	}
	if versionRows != 1 {
		return fmt.Errorf("ambiguous SQLite migration history: %d version rows", versionRows)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT GLOB 'sqlite_*'")
	if err != nil {
		return err
	}
	actualTables := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return err
		}
		actualTables[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(actualTables) != len(schemaDDL) {
		return fmt.Errorf("unexpected SQLite schema/migration tables: refuse foreign adoption")
	}
	for _, expected := range schemaDDL {
		if !actualTables[strings.Fields(expected)[2]] {
			return fmt.Errorf("missing declared schema table: refuse foreign adoption")
		}
	}
	for _, expected := range schemaDDL {
		name := strings.Fields(expected)[2]
		var actual string
		if err := s.db.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&actual); err != nil {
			return fmt.Errorf("missing exact schema table %s: %w", name, err)
		}
		if actual != expected {
			return fmt.Errorf("schema version %d changed table %s: refuse undeclared migration", SchemaVersion, name)
		}
	}
	// Validate every index in the new initial schema as well as tables. No
	// silently changed/foreign index may influence a security-scoped query.
	indexRows, err := s.db.QueryContext(ctx, "SELECT name,sql FROM sqlite_master WHERE type='index' AND sql IS NOT NULL")
	if err != nil {
		return err
	}
	actualIndexes := map[string]string{}
	for indexRows.Next() {
		var name, sqlText string
		if err := indexRows.Scan(&name, &sqlText); err != nil {
			_ = indexRows.Close()
			return err
		}
		actualIndexes[name] = sqlText
	}
	if err := indexRows.Err(); err != nil {
		_ = indexRows.Close()
		return err
	}
	if err := indexRows.Close(); err != nil {
		return err
	}
	if len(actualIndexes) != len(schemaIndexes) {
		return errors.New("unexpected SQLite schema indexes: refuse foreign adoption")
	}
	for _, expected := range schemaIndexes {
		words := strings.Fields(expected)
		nameOffset := 2 // CREATE INDEX <name>
		if len(words) > 3 && words[1] == "UNIQUE" {
			nameOffset = 3 // CREATE UNIQUE INDEX <name>
		}
		name := words[nameOffset]
		if actualIndexes[name] != expected {
			return fmt.Errorf("schema index %s changed: refuse foreign adoption", name)
		}
	}
	// A foreign trigger/view can silently change mutation semantics even when
	// the six declared table names and schema_version are unchanged.
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type IN ('trigger','view')").Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return errors.New("unexpected SQLite trigger/view: refuse foreign database")
	}
	var integrity string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("integrity check failed")
	}
	return nil
}
func (s *Store) init(fresh bool) error {
	if !fresh {
		if err := s.validateExistingSchema(); err != nil {
			return err
		}
	}

	for _, q := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	if !fresh {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	schema := append(append([]string{}, schemaDDL...), schemaIndexes...)
	schema = append(schema, fmt.Sprintf("INSERT INTO schema_version(version) VALUES (%d)", SchemaVersion))
	for _, q := range schema {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO cursor_secrets(id,secret) VALUES (1,?)", key); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO oauth_config(id,public_origin,password_hash,epoch) VALUES(1,'','',1)"); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Schema(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&v)
	return v, err
}

func (s *Store) IssueToken(ctx context.Context, ttl time.Duration) (string, Token, error) {
	if ttl <= 0 || ttl > 365*24*time.Hour {
		return "", Token{}, ErrInvalid
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", Token{}, err
	}
	raw := "bw1_" + hex.EncodeToString(b)
	id, err := newID()
	if err != nil {
		return "", Token{}, err
	}
	t := Token{ID: id, ActorID: id, Expires: time.Now().UTC().Add(ttl)}
	_, err = s.db.ExecContext(ctx, "INSERT INTO credentials (id,token_digest,expires_at,created_at) VALUES (?,?,?,?)", id, DigestToken(raw), t.Expires.Unix(), time.Now().Unix())
	if err != nil {
		return "", Token{}, err
	}
	return raw, t, nil
}
func (s *Store) VerifyToken(ctx context.Context, raw string) (Token, error) {
	if strings.HasPrefix(raw, "bwo1_") {
		return s.VerifyOAuthAccess(ctx, raw)
	}
	if !strings.HasPrefix(raw, "bw1_") || len(raw) != 68 {
		return Token{}, ErrRevoked
	}
	var t Token
	var expires int64
	var revoked int
	err := s.db.QueryRowContext(ctx, "SELECT id,expires_at,revoked FROM credentials WHERE token_digest=?", DigestToken(raw)).Scan(&t.ID, &expires, &revoked)
	if err != nil {
		return Token{}, ErrRevoked
	}
	t.ActorID = t.ID
	t.Expires = time.Unix(expires, 0).UTC()
	t.Revoked = revoked != 0
	if t.Revoked || !t.Expires.After(time.Now()) {
		return Token{}, ErrRevoked
	}
	return t, nil
}

// RevokeToken revokes one manual API token or the entire OAuth grant
// behind an OAuth access token. Without the grant revocation, a client
// could silently refresh a locally revoked access token.
func (s *Store) RevokeToken(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, "UPDATE credentials SET revoked=1 WHERE id=?", id)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	// For a manual token this updates zero rows. For an OAuth access
	// token all access/refresh credentials in its grant immediately fail
	// the unchanged verifier and tokenActive checks.
	if _, err = tx.ExecContext(ctx,
		"UPDATE oauth_grants SET revoked=1 WHERE id IN (SELECT grant_id FROM oauth_access WHERE token_id=?)", id); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) tokenActive(ctx context.Context, id string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM credentials c WHERE c.id=? AND c.revoked=0 AND c.expires_at>? AND (NOT EXISTS(SELECT 1 FROM oauth_access a WHERE a.token_id=c.id) OR EXISTS(SELECT 1 FROM oauth_access a JOIN oauth_grants g ON g.id=a.grant_id JOIN oauth_config o ON o.id=1 WHERE a.token_id=c.id AND g.revoked=0 AND g.epoch=o.epoch AND g.resource=o.public_origin||'/mcp'))", id, time.Now().Unix()).Scan(&n)
	return n == 1, err
}

// RequireActiveTokenID rechecks the durable credential immediately before a
// private long-poll result leaves the controller. Bearer auth at HTTP ingress
// is not sufficient when a token may expire or be revoked during wait_ms.
// This never retries, cancels, or alters the already-admitted native operation.
func (s *Store) RequireActiveTokenID(ctx context.Context, tokenID string) error {
	if !validHexID(tokenID) {
		return ErrRevoked
	}
	active, err := s.tokenActive(ctx, tokenID)
	if err != nil {
		return err
	}
	if !active {
		return ErrRevoked
	}
	return nil
}

// activeCredentialForActor verifies BOTH identities at the durable SQLite boundary.
// OAuth grants are stable actors but only a currently live, resource-bound access
// credential may read or admit work. A manual token is scoped to its own ID.
// Use the SAME transaction as admission/claim to prevent refresh/revoke races.
type credentialRowQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func activeCredentialForActor(ctx context.Context, q credentialRowQuery, actorID, tokenID string) (bool, error) {
	if !validHexID(actorID) || !validHexID(tokenID) {
		return false, nil
	}
	var count int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM credentials c
		LEFT JOIN oauth_access a ON a.token_id=c.id
		LEFT JOIN oauth_grants g ON g.id=a.grant_id
		LEFT JOIN oauth_config cfg ON cfg.id=1
		WHERE c.id=? AND COALESCE(a.grant_id,c.id)=?
		  AND c.revoked=0 AND c.expires_at>?
		  AND (a.grant_id IS NULL OR (g.revoked=0 AND g.epoch=cfg.epoch AND g.resource=cfg.public_origin||'/mcp'
		       AND cfg.public_origin!=''))`,
		tokenID, actorID, time.Now().Unix()).Scan(&count)
	return count == 1, err
}

// Admit persists the original immutable intent hash and sanitized replay payload.
// Concurrent equal requests must return exactly the original IDs and cause no native effect.
func (s *Store) Admit(ctx context.Context, a Admission) (Receipt, error) {
	return s.AdmitScoped(ctx, a)
}

// AdmitScoped selects the installed Scoped policy from the trusted controller,
// not from an MCP field. Exact replay still precedes all fresh-work fences.
func (s *Store) AdmitScoped(ctx context.Context, a Admission) (Receipt, error) {

	if a.Layer == "" || a.ActorID == "" || a.TokenID == "" || len(a.Key) < 16 || len(a.Key) > 128 || a.Action == "" ||
		len(a.SafeIntent) == 0 || len(a.SafeIntent) > 65536 || a.RequestID == "" ||
		!validRef(a.WorkRef) || !validRef(a.AgentRef) || len(a.ResourceKey) > 192 ||
		strings.ContainsAny(a.ResourceKey, "\x00\n\r") {
		return Receipt{}, ErrInvalid
	}
	claims, err := normalizeAdmissionResourceKeys(a)
	if err != nil {
		return Receipt{}, ErrInvalid
	}
	// A non-secret digest avoids storing raw client key.
	keyHash := digest(a.Key)
	// Labels are stored immutably but are not part of the native intent hash.
	// A retry that omits optional attribution reuses the original labels.
	intentHash := admissionIntentDigest(a, claims)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()
	active, err := activeCredentialForActor(ctx, tx, a.ActorID, a.TokenID)
	if err != nil {
		return Receipt{}, err
	}
	if !active {
		return Receipt{}, ErrRevoked
	}
	var found Receipt
	var priorHash, priorToken string
	var priorIntent []byte
	err = tx.QueryRowContext(ctx, "SELECT id,tracking_id,state,intent_digest,token_id,native_operation_id,work_ref,agent_ref,action,box_uuid,incarnation,error_class,created_at,updated_at,safe_intent FROM operations WHERE layer=? AND actor_id=? AND key_digest=?", a.Layer, a.ActorID, keyHash).Scan(&found.ID, &found.TrackingID, &found.State, &priorHash, &priorToken, &found.NativeOperationID, &found.WorkRef, &found.AgentRef, &found.Action, &found.BoxUUID, &found.Incarnation, &found.ErrorClass, &found.CreatedAt, &found.UpdatedAt, &priorIntent)
	if err == nil {
		// Omitted optional labels do not erase the original attribution.
		// Explicitly contradicting a prior label always conflicts.
		if priorHash != intentHash ||
			(a.WorkRef != "" && a.WorkRef != found.WorkRef) ||
			(a.AgentRef != "" && a.AgentRef != found.AgentRef) {
			return Receipt{}, ErrConflict
		}
		found.Duplicate = true
		found.NextAction = nextAction(found.State, found.Action, found.ID)
		decorateOperationResources(&found, priorIntent)
		return found, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, err
	}
	// A reviewed Project capability mutation has a genuine shared-policy
	// conflict until its exact result has been established. Replay above
	// and read-only inspection remain available.
	if err = projectRepairAdmissionBarrier(ctx, tx, a.Layer); err != nil {
		return Receipt{}, err
	}
	// Even a lost root ACL acknowledgement cannot reopen the Project. Exact
	// idempotent receipt replay above remains available.
	if err = scopedCreateAdmissionBarrier(ctx, tx, a); err != nil {
		return Receipt{}, err
	}
	if a.Action == ReadinessAction {
		return s.admitReadinessTx(ctx, tx, a, keyHash, intentHash)
	}
	// A dependency-aware delete owns the whole Project for the duration of
	// its exact child cleanup. Only private, linked children can bypass this
	// admission barrier; a caller-supplied idempotency key never can.
	if e := admissionBlock(ctx, tx, "SELECT CASE WHEN o.layer=c.layer THEN o.id ELSE '' END,o.state FROM operation_resource_claims c JOIN operations o ON o.id=c.operation_id WHERE c.layer=? AND c.resource_key=? AND o.action='box_delete' AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN') AND NOT EXISTS (SELECT 1 FROM recovery_audit r WHERE r.operation_id=o.id AND r.decision='RELEASED')", a.Layer, "delete-project:"+a.Layer); e != nil {
		return Receipt{}, e
	}
	cascade := false
	if a.CleanupDependencies {
		if a.Action != "box_delete" {
			return Receipt{}, ErrInvalid
		}
		cascade, err = validateDeleteAdmission(ctx, tx, a)
		if err != nil {
			return Receipt{}, err
		}
	}
	// An installed root Peer revoke temporarily stops ALL owned NICs in a
	// Project, including siblings not present in the original two-Box claim.
	// The SQLite admission writer provides a Project-wide exclusive barrier.
	// A root UNKNOWN may NEVER be bypassed by generic recovery RELEASED.
	if a.Action == "box_peer_set" || cascade {
		err = admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o
            WHERE o.layer=? AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')
            AND (o.action='box_peer_set' OR NOT EXISTS (SELECT 1 FROM recovery_audit r
              WHERE r.operation_id=o.id AND r.decision='RELEASED'))`, a.Layer)
	} else {
		err = admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o
            WHERE o.layer=? AND o.action='box_peer_set'
            AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')`, a.Layer)
	}
	if err != nil {
		return Receipt{}, err
	}
	// Reserve the native Box name across any potentially in-flight effect,
	// including a create that cannot know the native UUID until postread.
	// This is transactional with admission, not a process-local mutex.
	if a.ResourceKey != "" {
		if e := admissionBlock(ctx, tx, `SELECT o.id,o.state FROM operations o
            WHERE o.layer=? AND o.resource_key=?
            AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')
            AND NOT EXISTS (SELECT 1 FROM recovery_audit ra WHERE ra.operation_id=o.id AND ra.decision='RELEASED')`, a.Layer, a.ResourceKey); e != nil {
			return Receipt{}, e
		}
	}
	// Multi-resource locks are checked in the SAME SQLite admission
	// transaction. UNKNOWN claims remain latched until reviewed release.
	for _, key := range claims {
		if e := admissionBlock(ctx, tx, `SELECT CASE WHEN o.layer=c.layer THEN o.id ELSE '' END,o.state FROM operation_resource_claims c
            JOIN operations o ON o.id=c.operation_id WHERE c.layer=? AND c.resource_key=?
            AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')
            AND NOT EXISTS (SELECT 1 FROM recovery_audit ra WHERE ra.operation_id=o.id AND ra.decision='RELEASED')`, a.Layer, key); e != nil {
			return Receipt{}, e
		}
	}
	if err = validateEnvironmentAdmissionTx(ctx, tx, a, claims); err != nil {
		return Receipt{}, err
	}
	if err = validateVolumeAdmissionTx(ctx, tx, a, claims); err != nil {
		return Receipt{}, err
	}
	if err = validateArtifactAdmissionTx(ctx, tx, a); err != nil {
		return Receipt{}, err
	}
	if err = validateArchiveChildAdmissionTx(ctx, tx, a); err != nil {
		return Receipt{}, err
	}
	// An active peer grant, unknown network address fence or exposed proxy
	// forbids lifecycle mutations that could recycle an authorized native IP.
	// This is checked in the SAME transaction as per-Box/ACL admission locks.
	// S4-B2 intentionally has NO implicit revoke/release on Box deletion.
	if (a.Action == "box_delete" || a.Action == "box_stop" ||
		a.Action == "box_start" || a.Action == "box_restart" || a.Action == "box_update" || a.Action == "box_rebuild" || a.Action == "snapshot_restore") &&
		a.BoxUUID != "" && a.Incarnation != "" {
		var dependent int
		err = tx.QueryRowContext(ctx,
			"SELECT "+
				"(SELECT COUNT(*) FROM peer_grants WHERE project=? AND status!='REVOKED' "+
				"AND ((source_uuid=? AND source_incarnation=?) OR (target_uuid=? AND target_incarnation=?)))+"+
				"(SELECT COUNT(*) FROM forward_claims WHERE project=? AND box_uuid=? AND incarnation=? AND state!='REVOKED')",
			a.Layer, a.BoxUUID, a.Incarnation, a.BoxUUID, a.Incarnation,
			a.Layer, a.BoxUUID, a.Incarnation).Scan(&dependent)
		if err != nil {
			return Receipt{}, err
		}
		if !cascade {
			// Exact RESERVED initial pins are retained across ordinary lifecycle.
			// Incomplete, mismatched or quarantined bindings remain locked.
			if _, e := verifyDeletePinned(ctx, tx, a.Layer, a.BoxUUID, a.Incarnation); e != nil {
				return Receipt{}, ErrResourceLocked
			}
			if dependent != 0 {
				return Receipt{}, ErrDependencyReview
			}
		}
	}
	// A failed create may have left an exactly registered, still-owned Box.
	// Do not allow another create to claim its name merely because the
	// original operation has a terminal FAILED receipt. A new box_delete
	// for that exact UUID is still allowed after native postread.
	if a.Action == "box_create" && strings.HasPrefix(a.ResourceKey, "box:") {
		// Reserve capacity in the same serialized transaction as admission.
		// Exact original replay was resolved above and never uses a new slot.
		capacity, e := readProjectBoxCapacity(ctx, tx, a.Layer)
		if e != nil {
			return Receipt{}, e
		}
		if capacity.Remaining == 0 {
			return Receipt{}, ErrProjectCapacity
		}
		var owned int
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM owned_boxes
			WHERE project=? AND name=? AND state='OWNED'`,
			a.Layer, strings.TrimPrefix(a.ResourceKey, "box:")).Scan(&owned)
		if err != nil {
			return Receipt{}, err
		}
		if owned != 0 {
			return Receipt{}, ErrOwnedName
		}
	}
	// An original retained-output deletion currently in progress or requiring
	// independent review forbids admission of a new effect on the same native
	// Box/name. This participates in the SAME admission transaction as the
	// original mutation resource lock, preventing name-reuse TOCTOU.
	if a.BoxUUID != "" || a.ResourceKey != "" {
		var gcBusy int
		err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM exec_output_gc WHERE project=? "+
			"AND state IN ('DELETE_SENT','REVIEW_REQUIRED') AND "+
			"((?<>'' AND box_uuid=?) OR (?<>'' AND ('box:'||name)=?))",
			a.Layer, a.BoxUUID, a.BoxUUID, a.ResourceKey, a.ResourceKey).Scan(&gcBusy)
		if err != nil {
			return Receipt{}, err
		}
		if gcBusy > 0 {
			return Receipt{}, ErrResourceLocked
		}
	}
	if a.BoxUUID != "" && a.Incarnation != "" {
		// A different idempotency key cannot bypass an original UNKNOWN
		// native-resource claim. A local reviewed RELEASED audit may allow
		// a future NEW operation, but NEVER redispatches the original.
		// Preserve global UUID protection; only reveal a same-layer original.
		var id, status, layer string
		e := tx.QueryRowContext(ctx, `SELECT o.id,o.state,o.layer FROM operations o
            WHERE o.box_uuid=? AND o.incarnation=?
            AND o.state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','UNKNOWN')
            AND NOT EXISTS (SELECT 1 FROM recovery_audit a WHERE a.operation_id=o.id AND a.decision='RELEASED')
            ORDER BY (o.state='UNKNOWN') DESC,o.created_at,o.id LIMIT 1`, a.BoxUUID, a.Incarnation).Scan(&id, &status, &layer)
		if e == nil {
			if layer == a.Layer {
				return Receipt{}, newAdmissionBlock(id, status)
			}
			return Receipt{}, ErrResourceLocked
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return Receipt{}, e
		}
	}
	id, err := newID()
	if err != nil {
		return Receipt{}, err
	}
	tracking, err := newID()
	if err != nil {
		return Receipt{}, err
	}
	now := time.Now().UnixNano()
	_, err = tx.ExecContext(ctx, "INSERT INTO operations (id,tracking_id,request_id,layer,actor_id,token_id,key_digest,action,intent_digest,safe_intent,work_ref,agent_ref,resource_key,box_uuid,incarnation,state,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		id, tracking, a.RequestID, a.Layer, a.ActorID, a.TokenID, keyHash, a.Action, intentHash, a.SafeIntent, a.WorkRef, a.AgentRef, a.ResourceKey, a.BoxUUID, a.Incarnation, "ADMITTED", now, now)
	if err != nil {
		return Receipt{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state) VALUES (?,?,?)", id, now, "ADMITTED"); err != nil {
		return Receipt{}, err
	}
	for _, key := range claims {
		if _, err = tx.ExecContext(ctx, "INSERT INTO operation_resource_claims(operation_id,layer,resource_key) VALUES (?,?,?)", id, a.Layer, key); err != nil {
			return Receipt{}, err
		}
	}
	if cascade {
		if _, err = tx.ExecContext(ctx, "INSERT INTO operation_resource_claims(operation_id,layer,resource_key) VALUES(?,?,?)", id, a.Layer, "delete-project:"+a.Layer); err != nil {
			return Receipt{}, err
		}
	}
	if err = stageTransferAdmissionTx(ctx, tx, a, id); err != nil {
		return Receipt{}, err
	}
	if err = stageForwardAdmission(ctx, tx, a, id); err != nil {
		return Receipt{}, err
	}
	initialState := "ADMITTED"
	if a.Action == "image_alias" {
		// Controller-local metadata only: ownership, alias uniqueness, replay
		// and terminal state share this writer transaction. No native receipt.
		initialState = "SUCCEEDED"
		if _, err = tx.ExecContext(ctx, "UPDATE operations SET state='SUCCEEDED' WHERE id=?", id); err != nil {
			return Receipt{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES(?,?,'SUCCEEDED','ENV_ALIAS_METADATA_COMMITTED')", id, now); err != nil {
			return Receipt{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, err
	}
	r := Receipt{ID: id, TrackingID: tracking, State: initialState, WorkRef: a.WorkRef, AgentRef: a.AgentRef, Action: a.Action, BoxUUID: a.BoxUUID, Incarnation: a.Incarnation, CreatedAt: now, UpdatedAt: now, NextAction: nextAction(initialState, a.Action, id)}
	decorateOperationResources(&r, a.SafeIntent)
	return r, nil
}
func (s *Store) Get(ctx context.Context, id string) (Receipt, error) {
	var r Receipt
	err := s.db.QueryRowContext(ctx, "SELECT id,tracking_id,state,native_operation_id,work_ref,agent_ref,action,box_uuid,incarnation,error_class,created_at,updated_at FROM operations WHERE id=?", id).Scan(&r.ID, &r.TrackingID, &r.State, &r.NativeOperationID, &r.WorkRef, &r.AgentRef, &r.Action, &r.BoxUUID, &r.Incarnation, &r.ErrorClass, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err == nil {
		r.NextAction = nextAction(r.State, r.Action, r.ID)
	}
	return r, err
}
func (s *Store) transition(ctx context.Context, id, expected, next, nativeID, errClass string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, "UPDATE operations SET state=?,native_operation_id=CASE WHEN ?!='' THEN ? ELSE native_operation_id END,error_class=?,updated_at=? WHERE id=? AND state=?",
		next, nativeID, nativeID, errClass, time.Now().UnixNano(), id, expected)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrState
	}
	if next == "FAILED" || next == "UNKNOWN" {
		if err := settleTransferTransitionTx(ctx, tx, id, next); err != nil {
			return err
		}
	}
	if next == "FAILED" {
		if err := settleForwardNoEffectTx(ctx, tx, id); err != nil {
			return err
		}
		if expected == "DISPATCHING" {
			if err := releasePreDispatchCreatePinsTx(ctx, tx, id); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES (?,?,?,?)", id, time.Now().UnixNano(), next, errClass); err != nil {
		return err
	}
	return tx.Commit()
}

// Claim atomically verifies current token revocation and writes dispatch intent.
// Returning ErrRevoked means no native effect can be sent by this worker.
func (s *Store) Claim(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var token, actor, state string
	if err = tx.QueryRowContext(ctx, "SELECT token_id,actor_id,state FROM operations WHERE id=?", id).Scan(&token, &actor, &state); err != nil {
		return err
	}
	if state != "ADMITTED" {
		return ErrState
	}
	active, err := activeCredentialForActor(ctx, tx, actor, token)
	if err != nil {
		return err
	}
	next, reason := "DISPATCHING", ""
	if !active {
		next, reason = "FAILED", "AUTH_REVOKED_BEFORE_DISPATCH"
	}
	now := time.Now().UnixNano()
	if _, err = tx.ExecContext(ctx, "UPDATE operations SET state=?,error_class=?,updated_at=? WHERE id=? AND state='ADMITTED'", next, reason, now, id); err != nil {
		return err
	}
	if !active {
		if err := settleTransferTransitionTx(ctx, tx, id, "FAILED"); err != nil {
			return err
		}
		if err := settleForwardNoEffectTx(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES (?,?,?,?)", id, now, next, reason); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if !active {
		return ErrRevoked
	}
	return nil
}
func (s *Store) NativeAck(ctx context.Context, id, nativeID string) error {
	if nativeID == "" {
		return ErrInvalid
	}
	return s.transition(ctx, id, "DISPATCHING", "VERIFYING", nativeID, "")
}

// NativeEffectErrorUnknown preserves the exact original native receipt when
// the effect returned BOTH an Operation ID and an error. Such a pair proves
// that treating the error as pre-dispatch is unsafe; no retry or claim release.
func (s *Store) NativeEffectErrorUnknown(ctx context.Context, id, nativeID string) error {
	if nativeID == "" {
		return ErrInvalid
	}
	return s.transition(ctx, id, "DISPATCHING", "UNKNOWN", nativeID,
		"NATIVE_RECEIPT_WITH_EFFECT_ERROR")
}

// NativeAckUnknown preserves a trusted native Operation ID when a previously
// accepted native effect could not be durably ACKed in the normal transaction.
// The original remains UNKNOWN and retains its resource lock; no redispatch.
func (s *Store) NativeAckUnknown(ctx context.Context, id, nativeID string) error {
	if nativeID == "" {
		return ErrInvalid
	}
	return s.transition(ctx, id, "DISPATCHING", "UNKNOWN", nativeID, "NATIVE_ACK_DURABILITY_UNVERIFIED")
}
func (s *Store) Verified(ctx context.Context, id string) error {
	return s.transition(ctx, id, "VERIFYING", "SUCCEEDED", "", "")
}
func (s *Store) Unknown(ctx context.Context, id, from, reason string) error {
	if len(reason) > 120 {
		reason = reason[:120]
	}
	return s.transition(ctx, id, from, "UNKNOWN", "", reason)
}

// Recover never replays a possibly dispatched effect on process restart.
func (s *Store) Recover(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id,state FROM operations WHERE state IN ('ADMITTED','DISPATCHING','RUNNING','VERIFYING','OBSERVING')")
	if err != nil {
		return 0, err
	}
	type original struct {
		id    string
		state string
	}
	var ids []original
	for rows.Next() {
		var record original
		if err = rows.Scan(&record.id, &record.state); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, record)
	}
	if err = rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	for _, item := range ids {
		now := time.Now().UnixNano()
		next, reason := "UNKNOWN", "PROCESS_RESTART_OR_LOST_ACK"
		if item.state == "ADMITTED" || item.state == "OBSERVING" {
			// No Claim was committed and therefore the process was forbidden
			// from dispatching native work. The in-memory handler is gone:
			// do not silently replay an arbitrary old guest command.
			next, reason = "FAILED", "PROCESS_RESTART_BEFORE_DISPATCH"
		}
		if _, err = tx.ExecContext(ctx,
			"UPDATE operations SET state=?,error_class=?,updated_at=? WHERE id=? AND state=?",
			next, reason, now, item.id, item.state); err != nil {
			return 0, err
		}
		if err := settleTransferTransitionTx(ctx, tx, item.id, next); err != nil {
			return 0, err
		}
		if next == "FAILED" {
			if err := settleForwardNoEffectTx(ctx, tx, item.id); err != nil {
				return 0, err
			}
		}
		if _, err = tx.ExecContext(ctx,
			"INSERT INTO operation_events(operation_id,at,state,safe_detail) VALUES (?,?,?,?)",
			item.id, now, next, reason); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}
