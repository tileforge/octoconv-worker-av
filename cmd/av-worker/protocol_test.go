package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/tileforge/octoconv-worker-av/internal/convert"
)

func TestProtocolDialReadsAVVariables(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	ca := filepath.Join(dir, "ca.pem")
	manifest := filepath.Join(dir, "manifest.json")
	for _, path := range []string{cert, key, ca, manifest} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id := uuid.New()
	t.Setenv("AV_PROTOCOL_CORE_URL", "https://core.example")
	t.Setenv("AV_PROTOCOL_CLIENT_CERT", cert)
	t.Setenv("AV_PROTOCOL_CLIENT_KEY", key)
	t.Setenv("AV_PROTOCOL_CLIENT_CA", ca)
	t.Setenv("AV_PROTOCOL_WORKER_ID", id.String())
	t.Setenv("AV_PROTOCOL_MANIFEST_PATH", manifest)
	t.Setenv("AV_WORKER_CONCURRENCY", "")
	t.Setenv("AV_ENGINE_TIMEOUT", "90s")
	dial, err := loadProtocolDial()
	if err != nil {
		t.Fatal(err)
	}
	if !dial.ready || dial.workerID != id || dial.freeSlots != 1 || dial.core.Host != "core.example" || dial.engineLimit != 90*time.Second {
		t.Fatalf("dial %+v", dial)
	}
	t.Setenv("AV_WORKER_CONCURRENCY", "1 # one slot")
	dial, err = loadProtocolDial()
	if err != nil || dial.freeSlots != 1 {
		t.Fatalf("dial %+v %v", dial, err)
	}
}

func TestProtocolDialRejectsExtraSlots(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	ca := filepath.Join(dir, "ca.pem")
	manifest := filepath.Join(dir, "manifest.json")
	for _, path := range []string{cert, key, ca, manifest} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id := uuid.New()
	t.Setenv("AV_PROTOCOL_CORE_URL", "https://core.example")
	t.Setenv("AV_PROTOCOL_CLIENT_CERT", cert)
	t.Setenv("AV_PROTOCOL_CLIENT_KEY", key)
	t.Setenv("AV_PROTOCOL_CLIENT_CA", ca)
	t.Setenv("AV_PROTOCOL_WORKER_ID", id.String())
	t.Setenv("AV_PROTOCOL_MANIFEST_PATH", manifest)
	for _, value := range []string{"2", "0", "nope"} {
		t.Setenv("AV_WORKER_CONCURRENCY", value)
		if _, err := loadProtocolDial(); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestProtocolDialRejectsPartialEnvironment(t *testing.T) {
	for _, key := range []string{
		"AV_PROTOCOL_CORE_URL",
		"AV_PROTOCOL_CLIENT_CERT",
		"AV_PROTOCOL_CLIENT_KEY",
		"AV_PROTOCOL_CLIENT_CA",
		"AV_PROTOCOL_WORKER_ID",
		"AV_PROTOCOL_MANIFEST_PATH",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("AV_PROTOCOL_CORE_URL", "https://core.example")
	if _, err := loadProtocolDial(); err == nil {
		t.Fatal("partial dial")
	}
}

func TestProtocolDialRejectsCleartextAndUppercaseID(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	ca := filepath.Join(dir, "ca.pem")
	manifest := filepath.Join(dir, "manifest.json")
	for _, path := range []string{cert, key, ca, manifest} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id := uuid.New()
	t.Setenv("AV_PROTOCOL_CLIENT_CERT", cert)
	t.Setenv("AV_PROTOCOL_CLIENT_KEY", key)
	t.Setenv("AV_PROTOCOL_CLIENT_CA", ca)
	t.Setenv("AV_PROTOCOL_MANIFEST_PATH", manifest)
	t.Setenv("AV_PROTOCOL_WORKER_ID", id.String())
	t.Setenv("AV_PROTOCOL_CORE_URL", "http://core.example")
	if _, err := loadProtocolDial(); err == nil {
		t.Fatal("http dial")
	}
	t.Setenv("AV_PROTOCOL_CORE_URL", "https://core.example")
	t.Setenv("AV_PROTOCOL_WORKER_ID", strings.ToUpper(id.String()))
	if _, err := loadProtocolDial(); err == nil {
		t.Fatal("uppercase worker id")
	}
}

func TestRefuseLegacyStores(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_ADDR", "")
	if err := refuseLegacyStores(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "postgres://db.example/octo")
	if err := refuseLegacyStores(); err == nil {
		t.Fatal("database url")
	}
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_ADDR", "redis.example:6379")
	if err := refuseLegacyStores(); err == nil {
		t.Fatal("redis")
	}
}

func TestManifestOperation(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "schema", "manifest-av-convert.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := manifestOperation(raw)
	if err != nil || got != convert.OperationConvert {
		t.Fatalf("operation %q %v", got, err)
	}
	for _, body := range []string{
		`{"capabilities":[{"legacy":{"operation":"convert","engine":"cad"}}]}`,
		`{"capabilities":[{"legacy":{"operation":"render","engine":"document"}}]}`,
		`{"capabilities":[{"legacy":{"operation":"convert","engine":"document"}},{"legacy":{"operation":"convert","engine":"document"}}]}`,
	} {
		if _, err := manifestOperation([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestModuleDoesNotImportStores(t *testing.T) {
	forbidden := []string{
		"database/sql",
		"github.com/jackc/pgx",
		"github.com/redis/go-redis",
		"github.com/hibiken/asynq",
		"github.com/minio/minio-go",
	}
	set := token.NewFileSet()
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "vendor") {
			return fs.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(set, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imported := strings.Trim(spec.Path.Value, `"`)
			for _, bad := range forbidden {
				if imported == bad || strings.HasPrefix(imported, bad+"/") {
					t.Fatalf("%s imports %s", path, imported)
				}
			}
		}
		if entry.Name() != "main.go" {
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(body, []byte("DATABASE_URL")) || bytes.Contains(body, []byte("REDIS_ADDR")) {
				t.Fatalf("%s names a legacy store", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAssignmentOutputs(t *testing.T) {
	primary := fileLinkJSON{Role: "primary", Ordinal: 0, Href: "https://files/primary", Format: "pdf"}
	got, ok := assignmentOutputs([]fileLinkJSON{primary})
	if !ok || got.Href != primary.Href {
		t.Fatalf("primary %+v ok=%v", got, ok)
	}
	if _, ok = assignmentOutputs([]fileLinkJSON{primary, {Role: "measurements", Ordinal: 0, Href: "https://files/m", Format: "json"}}); ok {
		t.Fatal("measurements accepted")
	}
	if _, ok = assignmentOutputs([]fileLinkJSON{primary, primary}); ok {
		t.Fatal("two primaries accepted")
	}
	if _, ok = assignmentOutputs([]fileLinkJSON{{Role: "primary", Ordinal: 1, Href: "https://files/primary", Format: "pdf"}}); ok {
		t.Fatal("ordinal accepted")
	}
}

func TestAVEngineCode(t *testing.T) {
	if avEngineCode(context.DeadlineExceeded) != "timeout" {
		t.Fatal("timeout")
	}
	if avEngineCode(os.ErrNotExist) != "engine_error" {
		t.Fatal("engine")
	}
}

type deadlineTrip struct {
	base http.RoundTripper
	ok   bool
	left time.Duration
}

func (d *deadlineTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if !d.ok {
		if dl, ok := r.Context().Deadline(); ok {
			d.ok = true
			d.left = time.Until(dl)
		}
	}
	return d.base.RoundTrip(r)
}

func protocolTestClient(t *testing.T, handler http.Handler, trip *deadlineTrip) *protocolClient {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	core, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := srv.Client()
	if trip != nil {
		trip.base = httpClient.Transport
		httpClient.Transport = trip
	}
	return &protocolClient{
		core:     core,
		coreHTTP: httpClient,
		term:     make(chan struct{}),
	}
}

func TestHelloRequestHasDeadline(t *testing.T) {
	trip := &deadlineTrip{}
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"session_id":"sess","session_token":"token","lease_seconds":30,"pull_wait_seconds":0,"heartbeat_interval_seconds":10}`)
	}), trip)
	if _, err := c.hello(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !trip.ok {
		t.Fatal("hello has no deadline")
	}
	if trip.left > helloTimeout || trip.left < helloTimeout-2*time.Second {
		t.Fatalf("hello deadline %s", trip.left)
	}
}

func TestRenewRetryWaitStaysInsideTheLease(t *testing.T) {
	if got := renewRetryWait(time.Time{}, 1); got != time.Second {
		t.Fatalf("first backoff %s", got)
	}
	if got := renewRetryWait(time.Time{}, 2); got != 2*time.Second {
		t.Fatalf("second backoff %s", got)
	}
	if got := renewRetryWait(time.Time{}, 3); got != 4*time.Second {
		t.Fatalf("third backoff %s", got)
	}
	if got := renewRetryWait(time.Time{}, 6); got != 8*time.Second {
		t.Fatalf("capped backoff %s", got)
	}
	if got := renewRetryWait(time.Now().Add(-time.Second), 1); got != 0 {
		t.Fatalf("expired lease %s", got)
	}
	until := time.Now().Add(15 * time.Second)
	for failures := 1; failures <= 6; failures++ {
		wait := renewRetryWait(until, failures)
		if wait <= 0 || !time.Now().Add(wait).Before(until) {
			t.Fatalf("failures %d wait %s until %s", failures, wait, until)
		}
	}
	short := time.Now().Add(500 * time.Millisecond)
	wait := renewRetryWait(short, 4)
	if wait <= 0 || !time.Now().Add(wait).Before(short) {
		t.Fatalf("short lease wait %s", wait)
	}
}

func TestCappedWaitRenewsBeforeExpiry(t *testing.T) {
	if got := cappedWait(time.Time{}, 15*time.Second); got != 15*time.Second {
		t.Fatalf("open lease %s", got)
	}
	if got := cappedWait(time.Now().Add(-time.Second), renewEvery(30)); got != 0 {
		t.Fatalf("expired %s", got)
	}
	long := time.Now().Add(time.Minute)
	if got := cappedWait(long, renewEvery(30)); got != 15*time.Second {
		t.Fatalf("half interval %s", got)
	}
	until := time.Now().Add(10 * time.Second)
	before := time.Now()
	got := cappedWait(until, renewEvery(30))
	if got <= 0 || !before.Add(got).Before(until.Add(-10*time.Millisecond)) {
		t.Fatalf("short remainder %s until %s", got, until)
	}
}

func TestFailedRenewRetriesBeforeExpiry(t *testing.T) {
	var mu sync.Mutex
	posts := 0
	leaseUntil := time.Now().Add(2 * time.Second)
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/lease") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mu.Lock()
		posts++
		n := posts
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		raw, err := json.Marshal(map[string]string{
			"lease_expires_at": time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}), nil)
	c.leaseSeconds = 0
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempt, cancelAttempt := context.WithCancelCause(parent)
	defer cancelAttempt(context.Canceled)
	var flag stopFlag
	done := make(chan struct{})
	go func() {
		c.renewLoop(parent, attempt, cancelAttempt, &flag, assignmentJSON{AttemptID: "attempt", AttemptToken: "tok"}, leaseUntil, time.Now().Add(time.Hour))
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := posts
		mu.Unlock()
		if n >= 2 || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	got := posts
	mu.Unlock()
	if got < 2 || !time.Now().Before(leaseUntil) {
		t.Fatalf("posts %d at %s before %s", got, time.Now(), leaseUntil)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("renew loop")
	}
	if flag.outcome() == "lease_lost" {
		t.Fatal("lease lost after a recovered renew")
	}
}

func TestRenewFailuresStopAtExpiry(t *testing.T) {
	var mu sync.Mutex
	posts := 0
	leaseUntil := time.Now().Add(600 * time.Millisecond)
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/lease") {
			mu.Lock()
			posts++
			mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.leaseSeconds = 0
	parent := context.Background()
	attempt, cancelAttempt := context.WithCancelCause(parent)
	defer cancelAttempt(context.Canceled)
	var flag stopFlag
	done := make(chan struct{})
	go func() {
		c.renewLoop(parent, attempt, cancelAttempt, &flag, assignmentJSON{AttemptID: "attempt", AttemptToken: "tok"}, leaseUntil, time.Now().Add(time.Hour))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("renew loop")
	}
	since := time.Since(leaseUntil)
	if since < -50*time.Millisecond || since > 750*time.Millisecond {
		t.Fatalf("stopped %s after expiry", since)
	}
	mu.Lock()
	got := posts
	mu.Unlock()
	if got < 2 || flag.outcome() != "lease_lost" {
		t.Fatalf("posts %d outcome %s", got, flag.outcome())
	}
}

type blockConverter struct {
	entered chan struct{}
}

func (blockConverter) Pairs() []convert.Pair { return nil }

func (b blockConverter) Convert(ctx context.Context, _, _ string, _ map[string]any) error {
	close(b.entered)
	<-ctx.Done()
	return ctx.Err()
}

func TestHeartbeatSessionClosedStopsTheAttempt(t *testing.T) {
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("source"))
			return
		}
		if strings.Contains(r.URL.Path, "/heartbeat") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"session_closed"}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationConvert
	c.engineLimit = time.Minute
	c.sessionID = "sess"
	c.sessionToken = "token"
	c.leaseSeconds = 30
	entered := make(chan struct{})
	c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
		if op == convert.OperationConvert && from == "docx" && to == "pdf" {
			return blockConverter{entered: entered}, true
		}
		return nil, false
	}
	later := time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	href := c.core.String() + "/objects/docx"
	asgn := assignmentJSON{
		AttemptID:       "attempt",
		AttemptToken:    "attempt-token",
		AttemptDeadline: later,
		LeaseExpiresAt:  later,
		Limits:          limitsJSON{MaxOutputBytes: convert.MaxFileBytes},
		Inputs:          []fileLinkJSON{{Role: "source", Ordinal: 0, Href: href, Format: "docx"}},
		Outputs:         []fileLinkJSON{{Role: "primary", Ordinal: 0, Href: href, Format: "pdf"}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		select {
		case <-entered:
		case <-ctx.Done():
			return
		}
		_ = c.postHeartbeat(ctx, []byte(`{"protocol_version":2}`))
	}()
	err := c.runAssignment(ctx, asgn, controlJSON{})
	if !errors.Is(err, errSessionClosed) {
		t.Fatalf("assignment %v", err)
	}
	if !errors.Is(c.sessionFailure(), errSessionClosed) {
		t.Fatal("session stayed open")
	}
}

func TestHeartbeatLoopStopsAfterSessionClosed(t *testing.T) {
	var mu sync.Mutex
	heartbeats := 0
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		heartbeats++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"session_closed"}`))
	}), nil)
	c.sessionID = "sess"
	c.sessionToken = "token"
	c.beatEvery = 15 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c.heartbeatLoop(ctx)
	mu.Lock()
	got := heartbeats
	mu.Unlock()
	if got != 1 || !errors.Is(c.sessionFailure(), errSessionClosed) {
		t.Fatalf("heartbeats %d session %v", got, c.sessionFailure())
	}
}

func TestHeartbeatErrorLeavesTheAttemptRunning(t *testing.T) {
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}), nil)
	c.sessionID = "sess"
	c.sessionToken = "token"
	attempt, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	var flag stopFlag
	c.setActive(&liveAttempt{
		asgn:   assignmentJSON{AttemptID: "attempt"},
		parent: context.Background(),
		cancel: cancel,
		flag:   &flag,
	})
	if err := c.postHeartbeat(context.Background(), []byte(`{"protocol_version":2}`)); err != nil {
		t.Fatal(err)
	}
	if c.sessionFailure() != nil || attempt.Err() != nil || flag.outcome() != "" {
		t.Fatalf("session %v attempt %v outcome %s", c.sessionFailure(), attempt.Err(), flag.outcome())
	}
}

type fixedConverter struct {
	body []byte
}

func (fixedConverter) Pairs() []convert.Pair { return nil }

func (f fixedConverter) Convert(_ context.Context, _, outPath string, _ map[string]any) error {
	return os.WriteFile(outPath, f.body, 0o600)
}

type recordingConverter struct {
	opts map[string]any
}

func (recordingConverter) Pairs() []convert.Pair { return nil }

func (r *recordingConverter) Convert(_ context.Context, _, outPath string, opts map[string]any) error {
	r.opts = opts
	return os.WriteFile(outPath, []byte("frame"), 0o600)
}

func TestAssignmentParameters(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", "  {}  "} {
		opts, err := assignmentParameters(json.RawMessage(raw))
		if err != nil || opts != nil {
			t.Fatalf("%q -> %#v %v", raw, opts, err)
		}
	}
	opts, err := assignmentParameters(json.RawMessage(`{"timecode":0,"resolution_height":720,"codec":"hevc"}`))
	if err != nil {
		t.Fatal(err)
	}
	if opts["timecode"] != float64(0) || opts["resolution_height"] != float64(720) || opts["codec"] != "hevc" {
		t.Fatalf("%#v", opts)
	}
	if _, err := assignmentParameters(json.RawMessage(`[1]`)); err == nil {
		t.Fatal("array accepted")
	}
	if _, err := assignmentParameters(json.RawMessage(`"h264"`)); err == nil {
		t.Fatal("string accepted")
	}
}

func TestAVParametersReachTheConverter(t *testing.T) {
	var mu sync.Mutex
	var fails [][]byte
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("source"))
			return
		}
		if strings.Contains(r.URL.Path, "/fail") {
			mu.Lock()
			fails = append(fails, append([]byte(nil), body...))
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationConvert
	c.engineLimit = time.Minute
	c.leaseSeconds = 30
	c.sessionToken = "token"
	rec := &recordingConverter{}
	c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
		if op != convert.OperationConvert || from != "mov" || to != "mp4" {
			return nil, false
		}
		return rec, true
	}
	href := c.core.String() + "/objects/mov"
	asgn := assignmentJSON{
		AttemptID:       "mov-mp4",
		AttemptToken:    "attempt-token",
		AttemptDeadline: time.Now().Add(30 * time.Minute).Format(time.RFC3339Nano),
		LeaseExpiresAt:  time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		Limits:          limitsJSON{MaxOutputBytes: convert.MaxFileBytes},
		Inputs:          []fileLinkJSON{{Role: "source", Ordinal: 0, Href: href, Format: "mov"}},
		Outputs:         []fileLinkJSON{{Role: "primary", Ordinal: 0, Href: href, Format: "mp4"}},
		Parameters:      json.RawMessage(`{"resolution_height":1080,"codec":"hevc"}`),
	}
	if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
		t.Fatal(err)
	}
	if rec.opts["resolution_height"] != float64(1080) || rec.opts["codec"] != "hevc" {
		t.Fatalf("%#v", rec.opts)
	}

	rec.opts = map[string]any{"called": true}
	asgn.AttemptID = "bad-parameters"
	asgn.Parameters = json.RawMessage(`[1]`)
	if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
		t.Fatal(err)
	}
	if _, called := rec.opts["called"]; !called {
		t.Fatal("bad parameters reached the converter")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fails) != 1 {
		t.Fatalf("fail bodies %d", len(fails))
	}
	body := fails[0]
	if !bytes.Contains(body, []byte(`"protocol_version":2`)) || !bytes.Contains(body, []byte(`"engine_code":"engine_error"`)) || !bytes.Contains(body, []byte(`"message":"assignment"`)) {
		t.Fatalf("fail body %s", body)
	}
}

func TestAVPairsPostAnAcceptedComplete(t *testing.T) {
	pairs := (convert.AVConverter{}).Pairs()
	if len(pairs) != 35 {
		t.Fatalf("pairs %d", len(pairs))
	}
	var mu sync.Mutex
	puts := map[string]putBody{}
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte("source"))
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			puts[r.URL.Path] = putBody{body: body, contentType: r.Header.Get("Content-Type")}
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			if strings.Contains(r.URL.Path, "/complete") {
				if r.Header.Get("Octoconv-Attempt") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				mu.Lock()
				err = acceptAVComplete(raw, puts)
				mu.Unlock()
				if err != nil {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusConflict)
					_, _ = w.Write([]byte(`{"code":"artifact_rejected"}`))
					return
				}
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationConvert
	c.engineLimit = time.Minute
	c.leaseSeconds = 30
	c.sessionToken = "token"
	for _, pair := range pairs {
		body := []byte(pair.From + "->" + pair.To)
		c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
			if op != convert.OperationConvert || from != pair.From || to != pair.To {
				return nil, false
			}
			return fixedConverter{body: body}, true
		}
		href := c.core.String() + "/objects/" + pair.From + "-" + pair.To
		asgn := assignmentJSON{
			AttemptID:       pair.From + "-" + pair.To,
			AttemptToken:    "attempt-token",
			AttemptDeadline: time.Now().Add(30 * time.Minute).Format(time.RFC3339Nano),
			LeaseExpiresAt:  time.Now().Add(time.Hour).Format(time.RFC3339Nano),
			Limits:          limitsJSON{MaxOutputBytes: convert.MaxFileBytes},
			Inputs:          []fileLinkJSON{{Role: "source", Ordinal: 0, Href: href, Format: pair.From}},
			Outputs:         []fileLinkJSON{{Role: "primary", Ordinal: 0, Href: href, Format: pair.To}},
		}
		if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
			t.Fatalf("%s to %s: %v", pair.From, pair.To, err)
		}
		mu.Lock()
		put := puts["/objects/"+pair.From+"-"+pair.To]
		mu.Unlock()
		if !bytes.Equal(put.body, body) {
			t.Fatalf("%s to %s put %q", pair.From, pair.To, put.body)
		}
		if put.contentType != convert.MIMEType(pair.To) {
			t.Fatalf("%s to %s content type %s", pair.From, pair.To, put.contentType)
		}
	}
}

type putBody struct {
	body        []byte
	contentType string
}

func acceptAVComplete(raw []byte, puts map[string]putBody) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var body struct {
		ProtocolVersion int `json:"protocol_version"`
		Artifacts       []struct {
			Role        string `json:"role"`
			Ordinal     int    `json:"ordinal"`
			Format      string `json:"format"`
			ContentType string `json:"content_type"`
			SHA256      string `json:"sha256"`
			ByteSize    int64  `json:"byte_size"`
		} `json:"artifacts"`
	}
	if err := dec.Decode(&body); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return os.ErrInvalid
	}
	if body.ProtocolVersion != protocolVersion || len(body.Artifacts) != 1 {
		return os.ErrInvalid
	}
	art := body.Artifacts[0]
	if art.Role != "primary" || art.Ordinal != 0 || art.Format == "" {
		return os.ErrInvalid
	}
	if art.ContentType != convert.MIMEType(art.Format) || art.ByteSize < 0 || art.ByteSize > convert.MaxFileBytes {
		return os.ErrInvalid
	}
	if len(art.SHA256) != 64 || strings.ToLower(art.SHA256) != art.SHA256 {
		return os.ErrInvalid
	}
	var matched bool
	for _, put := range puts {
		sum := sha256.Sum256(put.body)
		if hex.EncodeToString(sum[:]) != art.SHA256 {
			continue
		}
		if put.contentType != art.ContentType || int64(len(put.body)) != art.ByteSize {
			return os.ErrInvalid
		}
		matched = true
	}
	if !matched {
		return os.ErrInvalid
	}
	return nil
}

func TestAttemptDeadlineStopsStalledDownload(t *testing.T) {
	failed := make(chan []byte, 1)
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			<-r.Context().Done()
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if strings.Contains(r.URL.Path, "/fail") {
			failed <- raw
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationConvert
	c.engineLimit = time.Minute
	href := c.core.String() + "/objects"
	asgn := assignmentJSON{
		AttemptID:       "attempt",
		AttemptToken:    "tok",
		AttemptDeadline: time.Now().Add(200 * time.Millisecond).Format(time.RFC3339Nano),
		LeaseExpiresAt:  time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		Inputs:          []fileLinkJSON{{Role: "source", Ordinal: 0, Href: href, Format: "docx"}},
		Outputs:         []fileLinkJSON{{Role: "primary", Ordinal: 0, Href: href, Format: "pdf"}},
	}
	done := make(chan error, 1)
	go func() {
		done <- c.runAssignment(context.Background(), asgn, controlJSON{})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("attempt ignored the deadline")
	}
	select {
	case body := <-failed:
		if !strings.Contains(string(body), `"engine_code":"timeout"`) {
			t.Fatalf("fail body %s", body)
		}
	default:
		t.Fatal("fail was not posted")
	}
}

func TestAVRenderManifestOperation(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "schema", "manifest-av-render.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := manifestOperation(raw)
	if err != nil || got != convert.OperationRender {
		t.Fatalf("operation %q %v", got, err)
	}
	if _, err := manifestOperation([]byte(`{"capabilities":[{"legacy":{"operation":"render","engine":"html"}}]}`)); err == nil {
		t.Fatal("html accepted")
	}
}

func TestAVRenderAssignmentNilOpts(t *testing.T) {
	var mu sync.Mutex
	var puts []putBody
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("source"))
			return
		}
		if r.Method == http.MethodPut {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			puts = append(puts, putBody{body: body, contentType: r.Header.Get("Content-Type")})
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationRender
	c.engineLimit = time.Minute
	c.leaseSeconds = 30
	c.sessionToken = "token"
	rec := &recordingConverter{}
	c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
		if op != convert.OperationRender || from != "mp4" || to != "png" {
			return nil, false
		}
		return rec, true
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage("null"), json.RawMessage("{}")} {
		rec.opts = map[string]any{"sentinel": true}
		mu.Lock()
		puts = nil
		mu.Unlock()
		asgn := renderAssignment(c, "mp4", "png", raw)
		if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if rec.opts != nil {
			t.Fatalf("%s opts %#v", raw, rec.opts)
		}
		mu.Lock()
		got := append([]putBody(nil), puts...)
		mu.Unlock()
		if len(got) != 1 || got[0].contentType != "image/png" || !bytes.Equal(got[0].body, []byte("frame")) {
			t.Fatalf("%s puts %+v", raw, got)
		}
	}
}

func TestAVRenderAssignmentParameters(t *testing.T) {
	var mu sync.Mutex
	var fails [][]byte
	puts := 0
	c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("source"))
			return
		}
		if r.Method == http.MethodPut {
			mu.Lock()
			puts++
			mu.Unlock()
		}
		if strings.Contains(r.URL.Path, "/fail") {
			mu.Lock()
			fails = append(fails, append([]byte(nil), body...))
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}), nil)
	c.fileHTTP = c.coreHTTP
	c.operation = convert.OperationRender
	c.engineLimit = time.Minute
	c.leaseSeconds = 30
	c.sessionToken = "token"
	rec := &recordingConverter{opts: map[string]any{"sentinel": true}}
	c.lookupOp = func(op, from, to string) (convert.Converter, bool) {
		if op != convert.OperationRender || from != "mp4" || to != "png" {
			return nil, false
		}
		return rec, true
	}
	for _, raw := range []string{
		`{"size":256}`,
		`{"timecode":1}`,
		`{"resolution_height":720}`,
		`{"codec":"h264"}`,
	} {
		before := len(fails)
		asgn := renderAssignment(c, "mp4", "png", json.RawMessage(raw))
		if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		mu.Lock()
		got := append([][]byte(nil), fails...)
		putCount := puts
		mu.Unlock()
		if putCount != 0 || len(got) != before+1 {
			t.Fatalf("%s puts %d fails %d", raw, putCount, len(got))
		}
		body := got[len(got)-1]
		if !bytes.Contains(body, []byte(`"protocol_version":2`)) || !bytes.Contains(body, []byte(`"engine_code":"engine_error"`)) || !bytes.Contains(body, []byte(`"message":"assignment"`)) {
			t.Fatalf("%s fail body %s", raw, body)
		}
		if _, called := rec.opts["sentinel"]; !called {
			t.Fatalf("%s reached the converter %#v", raw, rec.opts)
		}
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage("null"), json.RawMessage("{}")} {
		rec.opts = map[string]any{"sentinel": true}
		asgn := renderAssignment(c, "mp4", "png", raw)
		if err := c.runAssignment(context.Background(), asgn, controlJSON{}); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if rec.opts != nil {
			t.Fatalf("%s opts %#v", raw, rec.opts)
		}
	}
}

func renderAssignment(c *protocolClient, from, to string, parameters json.RawMessage) assignmentJSON {
	href := c.core.String() + "/objects/" + from
	return assignmentJSON{
		AttemptID:       from + "-" + to,
		AttemptToken:    "attempt-token",
		AttemptDeadline: time.Now().Add(30 * time.Minute).Format(time.RFC3339Nano),
		LeaseExpiresAt:  time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		Limits:          limitsJSON{MaxOutputBytes: convert.MaxFileBytes},
		Inputs:          []fileLinkJSON{{Role: "source", Ordinal: 0, Href: href, Format: from}},
		Outputs:         []fileLinkJSON{{Role: "primary", Ordinal: 0, Href: href, Format: to}},
		Parameters:      parameters,
	}
}

func TestStoryboardManifestOperation(t *testing.T) {
	raw, err := os.ReadFile("../../schema/manifest-av-storyboard.json")
	if err != nil {
		t.Fatal(err)
	}
	operation, err := manifestOperation(raw)
	if err != nil || operation != convert.OperationStoryboard {
		t.Fatalf("%s: %v", operation, err)
	}
	if convert.MIMEType("json") != "application/json" {
		t.Fatal("wrong JSON MIME")
	}
}

func TestOptimizeManifestOperation(t *testing.T) {
	raw, err := os.ReadFile("../../schema/manifest-av-optimize.json")
	if err != nil {
		t.Fatal(err)
	}
	op, err := manifestOperation(raw)
	if err != nil || op != "optimize" {
		t.Fatalf("operation %q %v", op, err)
	}
	var m struct {
		Capabilities []struct {
			ID      string
			Version int
			Client  string `json:"client_operation"`
			Formats []convert.Pair
		}
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	capability := m.Capabilities[0]
	if capability.ID != "octoconv.optimize.av" || capability.Version != 1 || capability.Client != op || len(capability.Formats) != 7 {
		t.Fatalf("unexpected capability %+v", capability)
	}
	for _, pair := range capability.Formats {
		if _, ok := convert.Default.LookupOp(op, pair.From, pair.To); !ok || pair.From != pair.To || convert.MIMEType(pair.To) == "application/octet-stream" {
			t.Errorf("unsupported pair %+v", pair)
		}
	}
}

func TestOptimizeAssignmentRejectedBeforeDownload(t *testing.T) {
	tests := []struct {
		name   string
		change func(*assignmentJSON)
	}{
		{"version", func(a *assignmentJSON) { a.CapabilityVersion++ }},
		{"id", func(a *assignmentJSON) { a.CapabilityID = "octoconv.convert.av" }},
		{"extra source", func(a *assignmentJSON) { a.Inputs = append(a.Inputs, a.Inputs[0]) }},
		{"extra output", func(a *assignmentJSON) { a.Outputs = append(a.Outputs, a.Outputs[0]) }},
		{"target", func(a *assignmentJSON) { a.Outputs[0].Format = "mov" }},
		{"quality", func(a *assignmentJSON) { a.Parameters = json.RawMessage(`{"quality":85}`) }},
		{"level", func(a *assignmentJSON) { a.Parameters = json.RawMessage(`{"level":"strong"}`) }},
		{"expired", func(a *assignmentJSON) { a.LeaseExpiresAt = time.Now().Add(-time.Second).Format(time.RFC3339Nano) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			terminal := make(chan string, 2)
			c := protocolTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch filepath.Base(r.URL.Path) {
				case "fail", "stopped":
					terminal <- filepath.Base(r.URL.Path)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.WriteHeader(http.StatusNoContent)
			}), nil)
			c.operation = "optimize"
			c.fileHTTP = c.coreHTTP
			a := renderAssignment(c, "mp4", "mp4", nil)
			a.CapabilityID = "octoconv.optimize.av"
			a.CapabilityVersion = 1
			test.change(&a)
			if err := c.runAssignment(t.Context(), a, controlJSON{}); err != nil {
				t.Fatal(err)
			}
			if len(terminal) != 1 {
				t.Fatalf("got %d terminal reports", len(terminal))
			}
		})
	}
}
