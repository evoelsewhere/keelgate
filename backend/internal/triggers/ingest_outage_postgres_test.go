package triggers

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// databaseLine stands between a pool and the database, so that a test can cut
// the connections as a restart of the database does, without stopping it.
type databaseLine struct {
	listener net.Listener
	target   string
	mu       sync.Mutex
	down     bool
	conns    []net.Conn
}

func newDatabaseLine(t *testing.T, target string) *databaseLine {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	line := &databaseLine{listener: l, target: target}
	go line.serve()
	t.Cleanup(func() {
		_ = l.Close()
		line.cut()
	})
	return line
}

func (l *databaseLine) serve() {
	for {
		in, err := l.listener.Accept()
		if err != nil {
			return
		}
		out, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", l.target)
		if err != nil {
			_ = in.Close()
			continue
		}
		l.mu.Lock()
		l.conns = append(l.conns, in, out)
		down := l.down
		l.mu.Unlock()
		if down {
			_, _ = in.Close(), out.Close()
			continue
		}
		go func() { _, _ = io.Copy(out, in) }()
		go func() { _, _ = io.Copy(in, out) }()
	}
}

// cut closes every connection and refuses new ones until restore.
func (l *databaseLine) cut() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = true
	for _, c := range l.conns {
		_ = c.Close()
	}
	l.conns = nil
}

func (l *databaseLine) restore() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = false
}

// A delivery that arrives while the database is away is answered 503, and the
// same delivery is taken once the database is back.
func TestPostgres_ADeliveryDuringADatabaseOutageIsTakenOnTheRetry(t *testing.T) {
	r, tenant := testRepo(t)
	src := seedSignedSource(t, r, tenant)

	cfg, err := pgxpool.ParseConfig(os.Getenv("KEELGATE_TEST_DB_URL"))
	if err != nil {
		t.Fatalf("parse the database address: %v", err)
	}
	line := newDatabaseLine(t, net.JoinHostPort(cfg.ConnConfig.Host, strconv.Itoa(int(cfg.ConnConfig.Port))))
	addr, _ := line.listener.Addr().(*net.TCPAddr)
	cfg.ConnConfig.Host, cfg.ConnConfig.Port = "127.0.0.1", uint16(addr.Port)
	cfg.ConnConfig.Fallbacks = nil
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	svc := pgService(t, &faultyRepo{postgresRepository: &postgresRepository{pool: storage.NewPool(pool)}})
	c := &Controller{svc: svc, logger: silentLogger()}
	post := func(delivery string) *httptest.ResponseRecorder {
		body := prBody("opened", "main")
		req := newRequest(t, http.MethodPost, "/webhooks/"+src.ID, map[string]string{"sourceID": src.ID}, body)
		req.Header = sign(pgHookSecret, body)
		req.Header.Set("X-GitHub-Delivery", delivery)
		return invoke(c.handleIngest, req)
	}

	line.cut()
	for range 3 {
		w := post("d-1")
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
			t.Fatalf("during the outage: status = %d, Retry-After = %q, want 503 with one", w.Code, w.Header().Get("Retry-After"))
		}
	}
	line.restore()
	deadline := time.Now().Add(5 * time.Second)
	code := post("d-1").Code
	for code == http.StatusServiceUnavailable && time.Now().Before(deadline) {
		code = post("d-1").Code
	}
	if code != http.StatusAccepted {
		t.Fatalf("after the outage: status = %d, want 202", code)
	}
	if code := post("d-1").Code; code != http.StatusOK {
		t.Errorf("a repeat of the stored delivery = %d, want 200", code)
	}
	var stored int
	if err := r.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM trigger_deliveries WHERE source_id = $1 AND redelivery_of IS NULL`, src.ID).Scan(&stored); err != nil {
		t.Fatalf("count the deliveries: %v", err)
	}
	if stored != 1 {
		t.Errorf("%d original deliveries stored, want 1", stored)
	}
}
