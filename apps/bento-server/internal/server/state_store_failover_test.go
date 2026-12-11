package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const stateStoreWorkspace = "/api/v1/workspaces/default"
const stateStoreOperations = "/api/v1/operations/"

func TestStateStoreFailoverHTTPS(t *testing.T) {
	bin := os.Getenv("BENTO_TEST_POSTGRES_BIN")
	if bin == "" {
		t.Skip("set BENTO_TEST_POSTGRES_BIN to a local PostgreSQL bin directory")
	}
	for _, boundary := range []string{"before-commit", "after-durable-commit"} {
		t.Run(boundary, func(t *testing.T) {
			testStateStoreFailover(t, bin, boundary == "after-durable-commit")
		})
	}
}

type stateStorePostgres struct {
	bin, dir string
	port     string
}

func newStateStorePostgres(t *testing.T, bin string) stateStorePostgres {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	return stateStorePostgres{bin, filepath.Join(t.TempDir(), "data"), port}
}

func stateStoreCommand(t *testing.T, ctx context.Context, bin, name string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, filepath.Join(bin, name), args...)
	// Local fixtures use explicit endpoints and a fresh cluster. Do not use
	// ambient PostgreSQL configuration, service files, or credential files.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "PGPASSFILE=/dev/null/bento"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
}

func (p stateStorePostgres) start(t *testing.T, ctx context.Context) {
	t.Helper()
	logPath := filepath.Join(filepath.Dir(p.dir), "postmaster.log")
	t.Cleanup(func() {
		if t.Failed() {
			if log, err := os.ReadFile(logPath); err == nil {
				t.Logf("PostgreSQL %s:\n%s", p.port, log)
			}
		}
	})
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(p.dir, "postmaster.pid")); os.IsNotExist(err) {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cleanup, filepath.Join(p.bin, "pg_ctl"), "-D", p.dir, "-w", "-t", "10", "-m", "immediate", "stop")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("stop isolated PostgreSQL on %s: %v: %s", p.port, err, out)
		}
	})
	stateStoreCommand(t, ctx, p.bin, "pg_ctl", "-D", p.dir, "-l", logPath, "-w", "-t", "10", "-o",
		"-h 127.0.0.1 -p "+p.port+" -c unix_socket_directories= -c synchronous_commit=remote_apply", "start")
}

func (p stateStorePostgres) control(t *testing.T, ctx context.Context, args ...string) {
	t.Helper()
	stateStoreCommand(t, ctx, p.bin, "pg_ctl", append([]string{"-D", p.dir, "-w", "-t", "10"}, args...)...)
}

func testStateStoreFailover(t *testing.T, bin string, committed bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	primary, standby := newStateStorePostgres(t, bin), newStateStorePostgres(t, bin)
	if primary.port == standby.port {
		t.Fatal("PostgreSQL fixtures require distinct loopback ports")
	}
	stateStoreCommand(t, ctx, bin, "initdb", "-D", primary.dir, "-U", "bentotest", "-A", "trust", "--no-locale")
	primary.start(t, ctx)
	const localDSN = "user=bentotest dbname=postgres sslmode=disable connect_timeout=2 passfile=/dev/null/bento service='' "
	pdb := stateStoreDB(t, localDSN+"hostaddr=127.0.0.1 port="+primary.port)
	standbyConn := localDSN + "hostaddr=127.0.0.1 port=" + primary.port + " application_name=bento_standby"
	stateStoreCommand(t, ctx, bin, "pg_basebackup", "-d", standbyConn, "-D", standby.dir, "-X", "stream", "-R", "-w")
	standby.start(t, ctx)
	sdb := stateStoreDB(t, localDSN+"hostaddr=127.0.0.1 port="+standby.port)
	stateStoreExec(t, ctx, pdb, "ALTER SYSTEM SET synchronous_standby_names = 'bento_standby'")
	stateStoreExec(t, ctx, pdb, "SELECT pg_reload_conf()")
	stateStoreWait(t, ctx, pdb, `SELECT EXISTS (SELECT 1 FROM pg_stat_replication
 WHERE application_name = 'bento_standby' AND state = 'streaming' AND sync_state = 'sync')`)

	appDB := stateStoreDB(t, localDSN+"hostaddr=127.0.0.1,127.0.0.1 port="+primary.port+","+standby.port+
		" target_session_attrs=read-write application_name=bento_api")
	idp := admissionIssuer(t)
	t.Cleanup(idp.Close)
	provider := &stateStoreProvider{}
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	host := portal.Listener.Addr().String()
	origin := "https://" + host
	cfg := config.Config{
		Origin: origin, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "control"}: "control",
			{Issuer: idp.URL, Subject: "fault"}:   "fault",
		},
		Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}
	handler, err := serverHandler(ctx, cfg, &workspace.Service{DB: appDB, Provider: provider, Template: "test"})
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	control := stateStoreLogin(t, ctx, portal, idp, "control")
	fault := stateStoreLogin(t, ctx, portal, idp, "fault")
	controlOp := stateStoreDo(t, ctx, control, origin, http.MethodPost, stateStoreWorkspace+"/open", "control-key", 202)
	stateStoreDo(t, ctx, control, origin, http.MethodGet, stateStoreOperations+controlOp.ID, "", 200)
	controlRow := stateStoreRow(t, ctx, pdb, "control-key")
	if controlOp.ID == "" || controlRow.OperationID != controlOp.ID || controlRow.Instance == "" {
		t.Fatalf("control operation was not bound: %+v, %+v", controlOp, controlRow)
	}

	if committed {
		stateStoreExec(t, ctx, sdb, "SELECT pg_wal_replay_pause()")
		stateStoreWait(t, ctx, sdb, "SELECT pg_get_wal_replay_pause_state() = 'paused'")
	} else {
		stateStoreExec(t, ctx, pdb, `CREATE FUNCTION wait_for_failover() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
   IF NEW.member_id = 'fault' THEN PERFORM pg_advisory_xact_lock(603); END IF;
   RETURN NEW;
 END; $$;
 CREATE TRIGGER wait_for_failover BEFORE INSERT ON default_workspace FOR EACH ROW EXECUTE FUNCTION wait_for_failover()`)
		lock, err := pdb.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if _, err := lock.ExecContext(ctx, "SELECT pg_advisory_lock(603)"); err != nil {
			t.Fatal(err)
		}
	}

	receipt := make(chan stateStoreReply, 1)
	go func() {
		receipt <- stateStoreRequest(ctx, fault, origin, http.MethodPost, stateStoreWorkspace+"/open", "fault-key")
	}()
	waitEvent := "advisory"
	if committed {
		waitEvent = "SyncRep"
	}
	stateStoreWait(t, ctx, pdb, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
 WHERE application_name = 'bento_api' AND wait_event = $1 AND state = 'active'
 AND ($1 <> 'SyncRep' OR query = 'COMMIT'))`, waitEvent)
	if committed {
		var lsn string
		if err := pdb.QueryRowContext(ctx, "SELECT pg_current_wal_flush_lsn()").Scan(&lsn); err != nil {
			t.Fatal(err)
		}
		stateStoreWait(t, ctx, sdb, "SELECT pg_last_wal_receive_lsn() >= $1::pg_lsn", lsn)
		t.Logf("primary COMMIT waiting for replay; standby received and flushed WAL through %s", lsn)
	}
	if row := stateStoreRow(t, ctx, sdb, "fault-key"); row.OperationID != "" {
		t.Fatalf("fault request already visible before cutting primary: %+v", row)
	}

	primary.control(t, ctx, "-m", "immediate", "stop")
	assertStateStoreReply(t, <-receipt, 503)
	stateStoreDo(t, ctx, fault, origin, http.MethodPost, stateStoreWorkspace+"/open", "fault-key", 503)
	stateStoreDo(t, ctx, control, origin, http.MethodGet, stateStoreOperations+controlOp.ID, "", 503)
	stateStoreDo(t, ctx, control, origin, http.MethodGet, stateStoreWorkspace, "", 503)
	stateStoreDo(t, ctx, control, origin, http.MethodPost, "/api/v1/workspaces/"+controlRow.WorkspaceID+"/stop", "stop-key", 503)
	stateStoreDo(t, ctx, control, origin, http.MethodGet, "/", "", 503)
	stateStoreDo(t, ctx, portal.Client(), origin, http.MethodGet, stateStoreWorkspace, "", 401)
	if calls := provider.snapshot(); len(calls) != 1 {
		t.Fatalf("interrupted requests reached the Provider: %+v", calls)
	}
	if committed {
		stateStoreExec(t, ctx, sdb, "SELECT pg_wal_replay_resume()")
	}
	standby.control(t, ctx, "promote")
	stateStoreWait(t, ctx, sdb, "SELECT NOT pg_is_in_recovery()")
	if !committed {
		stateStoreExec(t, ctx, sdb, "DROP TRIGGER wait_for_failover ON default_workspace")
	}
	query := func(client *http.Client, id string) stateStoreReply {
		return stateStoreDo(t, ctx, client, origin, http.MethodGet, stateStoreOperations+id, "", 200)
	}
	if got := query(control, controlOp.ID); got.ID != controlOp.ID || got.Status != "succeeded" ||
		stateStoreRow(t, ctx, sdb, "control-key") != controlRow {
		t.Fatalf("confirmed control operation changed after promotion: %+v", got)
	}
	controlReplay := stateStoreDo(t, ctx, control, origin, http.MethodPost, stateStoreWorkspace+"/open", "control-key", 202)
	if controlReplay.ID != controlOp.ID || controlReplay.Status != "succeeded" || controlReplay.Location != stateStoreOperations+controlOp.ID {
		t.Fatalf("confirmed operation replay changed after promotion: %+v", controlReplay)
	}
	beforeRetry := stateStoreRow(t, ctx, sdb, "fault-key")
	if committed != (beforeRetry.OperationID != "") || beforeRetry.Instance != "" {
		t.Fatalf("unexpected stored or allocated operation at promotion: %+v", beforeRetry)
	}
	retry := stateStoreDo(t, ctx, fault, origin, http.MethodPost, stateStoreWorkspace+"/open", "fault-key", 202)
	if got := query(fault, retry.ID); got.ID != retry.ID || got.Status != "succeeded" {
		t.Fatalf("retried operation did not succeed: %+v", got)
	}
	replay := stateStoreDo(t, ctx, fault, origin, http.MethodPost, stateStoreWorkspace+"/open", "fault-key", 202)
	final := stateStoreRow(t, ctx, sdb, "fault-key")
	if retry.ID == "" || retry.Location != stateStoreOperations+retry.ID || replay.ID != retry.ID ||
		replay.Location != retry.Location || final.OperationID != retry.ID || final.Instance == "" ||
		(committed && (final.OperationID != beforeRetry.OperationID ||
			final.WorkspaceID != beforeRetry.WorkspaceID || final.AllocationKey != beforeRetry.AllocationKey)) {
		t.Fatalf("receipt or stored identity changed: before=%+v retry=%+v replay=%+v stored=%+v", beforeRetry, retry, replay, final)
	}
	calls := provider.snapshot()
	if len(calls) != 2 || calls[1].WorkspaceID != final.WorkspaceID || calls[1].Key != final.AllocationKey ||
		calls[1].MemberID != "fault" {
		t.Fatalf("Provider calls do not match the two original allocations: %+v", calls)
	}
	t.Logf("interrupted/retried while unavailable: 503; control %s: 200/succeeded after promotion; fault stored before retry=%t; retry/replay 202 %s; Provider calls=%d",
		controlOp.ID, committed, retry.ID, len(calls))
}

type stateStoreProvider struct{ isolationProvider }

func (p *stateStoreProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	for _, allocation := range p.snapshot() {
		if allocation == a {
			return p.isolationProvider.Inspect(ctx, a)
		}
	}
	return environment.Observation{}, nil
}

func stateStoreDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func stateStoreExec(t *testing.T, ctx context.Context, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(ctx, query); err != nil {
		t.Fatal(err)
	}
}

func stateStoreWait(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var ready bool
		if err := db.QueryRowContext(ctx, query, args...).Scan(&ready); err != nil {
			t.Fatal(err)
		}
		if ready {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s: %v", query, args)
		case <-ticker.C:
		}
	}
}

type stateStoreBinding struct{ OperationID, WorkspaceID, AllocationKey, Instance string }

func stateStoreRow(t *testing.T, ctx context.Context, db *sql.DB, key string) (out stateStoreBinding) {
	t.Helper()
	err := db.QueryRowContext(ctx, `SELECT operation_id, workspace_id, allocation_key, COALESCE(instance, '')
 FROM default_workspace JOIN workspace_initial_open_key USING (workspace_id) WHERE idempotency_key = $1`, key).
		Scan(&out.OperationID, &out.WorkspaceID, &out.AllocationKey, &out.Instance)
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return out
}

func stateStoreLogin(t *testing.T, ctx context.Context, portal, idp *httptest.Server, subject string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: portal.Client().Transport, Jar: jar, Timeout: 40 * time.Second}
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 8 {
			return fmt.Errorf("too many login redirects")
		}
		if r.URL.Host == idp.Listener.Addr().String() && r.URL.Path == "/authorize" {
			query := r.URL.Query()
			query.Set("test_subject", subject)
			r.URL.RawQuery = query.Encode()
		}
		return nil
	}
	stateStoreDo(t, ctx, client, portal.URL, http.MethodGet, "/login", "", 200)
	// API checks assert the direct HTTPS receipt, including during an outage.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

type stateStoreReply struct {
	ID       string `json:"operationId"`
	Status   string `json:"status"`
	Location string `json:"-"`
	code     int
	err      error
}

func stateStoreRequest(ctx context.Context, client *http.Client, origin, method, path, key string) (out stateStoreReply) {
	req, err := http.NewRequestWithContext(ctx, method, origin+path, nil)
	if err != nil {
		out.err = err
		return
	}
	if key != "" {
		req.Header.Set("Origin", origin)
		req.Header.Set("Idempotency-Key", key)
	}
	response, err := client.Do(req)
	if err != nil {
		out.err = err
		return
	}
	defer response.Body.Close()
	out.code, out.Location = response.StatusCode, response.Header.Get("Location")
	if out.code == 202 || (out.code == 200 && path != "/login") {
		out.err = json.NewDecoder(response.Body).Decode(&out)
	} else {
		_, out.err = io.Copy(io.Discard, response.Body)
	}
	return
}

func stateStoreDo(t *testing.T, ctx context.Context, client *http.Client, origin, method, path, key string, status int) stateStoreReply {
	t.Helper()
	reply := stateStoreRequest(ctx, client, origin, method, path, key)
	assertStateStoreReply(t, reply, status)
	return reply
}

func assertStateStoreReply(t *testing.T, got stateStoreReply, status int) {
	t.Helper()
	if got.err != nil || got.code != status || (status == 503 && got.Location != "") {
		t.Fatalf("HTTPS receipt: %+v; want status %d", got, status)
	}
}
