// Package server coordinates a single controller. All state transitions pass
// through mu. A project document is the unit of atomic admission in SQLite.
// Output segments and workspace bytes never enter this document.
package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"boxmyagent/internal/agent"
	"boxmyagent/internal/gateway"
	rt "boxmyagent/internal/runtime"
	_ "github.com/mattn/go-sqlite3"
)

type M = map[string]any
type Config struct {
	LocalPythonCache                                    bool
	Models                                              agent.Providers
	GPUProof, Kubernetes                                string
	LiveFork                                            bool
	FirecrackerSocket                                   string
	ProjectLimits                                       map[string]Limits
	Dir, Backend, Image                                 string
	Dev, Egress                                         bool
	Images                                              map[string]string
	MaxCPU, MaxMemoryMB, MaxDiskMB, ReserveMB, MaxBoxes int
	Master                                              []byte
}
type provider struct {
	prepareLocal func(string) (rt.Starter, error)
	check        func(string) error
	start, fence func(context.Context, rt.Spec) error
	run          func(context.Context, rt.Spec, rt.Command, io.Reader, io.Writer, io.Writer) (int, error)
	devices      func(context.Context, string, string, string) ([]string, error)
}
type Server struct {
	pythonCache  string
	brancher     liveProvider
	liveDisabled bool
	closeVM      func()
	claims       volumes
	Config
	mu        sync.Mutex
	db        *sql.DB
	lock      *os.File
	projects  map[string]*project
	proxy     map[string]*gateway.Proxy
	live      map[string]*process
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	engine    provider
	unhealthy bool
}
type project struct {
	Managed   agent.State
	ID        string
	Keys      map[string]*key
	Boxes     map[string]*box
	Jobs      map[string]*job
	Ops       map[string]*operation
	Snapshots map[string]*snapshot
	Secrets   map[string]gateway.Secret
}
type key struct {
	ID          string     `json:"id"`
	SessionHash string     `json:"session_hash,omitempty"`
	Name        string     `json:"name"`
	Hash        string     `json:"hash,omitempty"`
	Scopes      []string   `json:"scopes"`
	Tools       []string   `json:"tools,omitempty"`
	Boxes       []string   `json:"sandbox_ids,omitempty"`
	Expires     *time.Time `json:"expires_at,omitempty"`
	Revoked     bool       `json:"revoked"`
}
type retiredWriter struct {
	Generation int
	Instance   string
}
type box struct {
	// Saved in the project transaction before changing a Kubernetes writer.
	KubeRetired                                                  *retiredWriter `json:",omitempty"`
	LocalCleanup                                                 bool           `json:",omitempty"`
	SessionOwned                                                 bool
	GPU                                                          []string
	ID, Name, Image, Backend, State, Owner, Instance, Checkpoint string
	Parents                                                      []string
	Grantors                                                     map[string]string
	SuspendedHash                                                string
	HTTPActor                                                    string
	Generation, CPU, Memory, Disk, Idle                          int
	Updated, SnapshotAt                                          time.Time
	Expiry                                                       *time.Time
	Policy                                                       gateway.Policy
	Recovery                                                     M
	Journal                                                      []M
	Warning                                                      string
}
type operation struct {
	Committed                              bool     `json:",omitempty"`
	Copies                                 []string `json:",omitempty"`
	ID, Box, State, Request, Action, Error string
	Generation                             int
	Children                               []string
	Memory                                 bool      `json:",omitempty"`
	Live                                   *liveFork `json:",omitempty"`
}
type snapshot struct {
	ID, Box, Hash, Name string
	Generation, Seq     int
	Size                int64
	At                  time.Time
	Auto                bool
}
type artifact struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	Size    int       `json:"bytes"`
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires_at"`
}
type job struct {
	BranchOp                                                                string `json:",omitempty"`
	Released                                                                bool   `json:",omitempty"`
	ParentCommand                                                           string `json:",omitempty"`
	ID, Run, Box, Principal, Tool, State, Dispatch, Outcome, Reason, Signal string
	Generation, Policy, Timeout                                             int
	Auto, Delete, Exact, Terminal                                           bool
	Started, Finished                                                       *time.Time
	Created, Deadline                                                       time.Time
	Manifest, Input, ArtifactStatus, Cleanup                                string
	Exit                                                                    *int
	Artifacts                                                               []artifact
	First, Next                                                             int
	// Never store submitted argv or environment in retry rows or logs.
	command rt.Command
	collect []string
	// Created only for active observers, never serialized into the project.
	completion chan struct{}
}

func (j *job) done() bool { return j.Finished != nil }
func now() time.Time      { return time.Now().UTC() }
func id(prefix string) string {
	var b [16]byte
	rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func encode(x any) []byte {
	b, e := json.Marshal(x)
	if e != nil {
		panic(e)
	}
	return b
}
func (k *key) valid() bool {
	return k != nil && !k.Revoked && (k.Expires == nil || now().Before(*k.Expires))
}
func (k *key) has(scope string) bool {
	return k.valid() && (slices.Contains(k.Scopes, "admin") || slices.Contains(k.Scopes, scope))
}
func (k *key) access(b *box) bool {
	if !k.valid() || b == nil {
		return false
	}
	if len(k.Boxes) == 0 {
		return len(k.Tools) == 0
	}
	if !slices.Contains(k.Boxes, b.ID) {
		return false
	}
	for _, p := range b.Parents {
		if !slices.Contains(k.Boxes, p) {
			return false
		}
	}
	return true
}
func (p *project) issue(k *key) string {
	secret := id("abx") + id("")
	k.Hash = digest([]byte(secret))
	k.ID = id("key")
	p.Keys[k.ID] = k
	return secret
}

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func (s *Server) Bootstrap(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !namePattern.MatchString(name) {
		return "", errors.New("invalid project")
	}
	p := s.projects[name]
	if p == nil {
		p = &project{agent.State{}, name, map[string]*key{}, map[string]*box{}, map[string]*job{}, map[string]*operation{}, map[string]*snapshot{}, map[string]gateway.Secret{}}
		s.projects[name] = p
	}
	token := p.issue(&key{Name: "operator", Scopes: []string{"admin"}})
	return token, s.save(p)
}

const schema = `
CREATE TABLE IF NOT EXISTS projects(id TEXT PRIMARY KEY, doc BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS retries(project TEXT REFERENCES projects(id),scope TEXT,hash TEXT,expiry INTEGER,status INTEGER,result BLOB,target TEXT, PRIMARY KEY(project,scope));
CREATE INDEX IF NOT EXISTS retry_times ON retries(project,expiry);
CREATE TABLE IF NOT EXISTS events(project TEXT REFERENCES projects(id),cmd TEXT,seq INTEGER,stream TEXT,size INTEGER,hash TEXT,PRIMARY KEY(project,cmd,seq));
CREATE TABLE IF NOT EXISTS audit(seq INTEGER PRIMARY KEY,project TEXT,entry BLOB);
PRAGMA user_version=1;`

func open(c Config, engine provider) (*Server, error) {
	if c.Dir == "" || len(c.Master) != 32 {
		return nil, errors.New("private data directory and separate 32-byte key required")
	}
	if c.Backend == "" {
		c.Backend = "gvisor"
	}
	if c.Backend != "gvisor" && c.Backend != "kubernetes" && (!c.Dev || (c.Backend != "local" && c.Backend != "docker" && c.Backend != "firecracker")) {
		return nil, errors.New("unsupported backend or missing --dev")
	}
	if c.Backend == "local" && c.Egress {
		return nil, errors.New("local is offline only")
	}
	if c.MaxCPU < 0 || c.MaxMemoryMB < 0 || c.MaxDiskMB < 0 || c.ReserveMB < 0 || c.MaxBoxes < 0 {
		return nil, errors.New("budgets must be non-negative")
	}
	if c.Image == "" {
		c.Image = "python-tests"
	}
	if c.MaxCPU == 0 {
		c.MaxCPU = 8
	}
	if c.MaxMemoryMB == 0 {
		c.MaxMemoryMB = 8192
	}
	if c.MaxDiskMB == 0 {
		c.MaxDiskMB = 81920
	}
	if c.MaxBoxes == 0 {
		c.MaxBoxes = 8
	}
	if c.ReserveMB == 0 {
		c.ReserveMB = 1024
	}
	return openStore(c, engine)
}

// The offline fork trial uses the same exclusive SQLite writer and durable
// project records without serving requests or enabling a runtime.
func openStore(c Config, engine provider) (*Server, error) {
	if err := os.MkdirAll(c.Dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(c.Dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("data directory must be private (0700)")
	}
	c.Dir, err = filepath.Abs(c.Dir)
	if err != nil {
		return nil, err
	}
	c.Dir, err = filepath.EvalSymlinks(c.Dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Join(c.Dir, "boxes"), 0700); err != nil {
		return nil, err
	}
	lock, err := os.Open(c.Dir)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, errors.New("another controller owns this data directory")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{Config: c, engine: engine, lock: lock, projects: map[string]*project{}, live: map[string]*process{}, proxy: map[string]*gateway.Proxy{}, ctx: ctx, cancel: cancel}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	u := url.URL{Scheme: "file", Path: filepath.Join(c.Dir, "controller.sqlite")}
	s.db, err = sql.Open("sqlite3", u.String()+"?_journal_mode=WAL&_synchronous=FULL&_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	s.db.SetMaxOpenConns(1)
	var version int
	if err = s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return nil, err
	}
	if version > 1 {
		err = errors.New("newer schema detected, use the corresponding controller")
		return nil, err
	}
	if _, err = s.db.Exec(schema); err != nil {
		return nil, err
	}
	if _, err = s.db.Exec("CREATE TABLE IF NOT EXISTS installation(checksum TEXT PRIMARY KEY)"); err != nil {
		return nil, err
	}
	var checksum string
	if err = s.db.QueryRow("SELECT checksum FROM installation").Scan(&checksum); errors.Is(err, sql.ErrNoRows) {
		_, err = s.db.Exec("INSERT INTO installation VALUES (?)", digest(c.Master))
	} else if err == nil && checksum != digest(c.Master) {
		err = errors.New("master key does not match this installation")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT doc FROM projects")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var p project
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		s.projects[p.ID] = &p
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Server) Close() {
	s.cancel()
	s.wg.Wait()
	if s.pythonCache != "" {
		os.RemoveAll(s.pythonCache)
	}
	if s.closeVM != nil {
		s.closeVM()
	}
	for _, v := range s.proxy {
		v.Close()
	}
	if s.db != nil {
		s.db.Close()
	}
	s.lock.Close()
}
func (s *Server) save(p *project) error {
	result, err := s.db.Exec("INSERT INTO projects VALUES(?,?) ON CONFLICT(id) DO UPDATE SET doc=excluded.doc", p.ID, encode(p))
	if err == nil {
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			err = errors.New("incomplete project transaction")
		}
	}
	if err != nil {
		s.unhealthy = true
	}
	return err
}
func (s *Server) audit(project string, entry M) {
	entry["at"] = now()
	if _, err := s.db.Exec("INSERT INTO audit(project,entry) VALUES(?,?)", project, encode(entry)); err != nil {
		s.unhealthy = true
	}
}
func (s *Server) dir(parts ...string) string {
	if len(parts) > 0 && strings.HasPrefix(parts[0], "sb_") {
		parts = append([]string{"boxes"}, parts...)
	}
	return filepath.Join(append([]string{s.Dir}, parts...)...)
}
func (s *Server) spawn(f func()) { s.wg.Add(1); go func() { defer s.wg.Done(); f() }() }
