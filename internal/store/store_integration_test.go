package store

// Integration tests against a real Postgres. They are skipped unless
// TEST_DATABASE_URL is set, and they DROP the `app` schema first, so point it
// at a throwaway database only, e.g.:
//
//	docker run -d --name pg -p 55432:5432 -e POSTGRES_PASSWORD=pw postgres:16-alpine
//	TEST_DATABASE_URL=postgres://postgres:pw@localhost:55432/postgres?sslmode=disable go test ./internal/store/

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

func testDB(t *testing.T) *DB {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Pool.Exec(ctx, "DROP SCHEMA IF EXISTS app CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// Cheap hasher so tests are not dominated by bcrypt cost 12.
type fastHasher struct{}

func (fastHasher) Hash(p string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.MinCost)
	return string(h), err
}
func (fastHasher) Matches(h, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(h), []byte(p)) == nil
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func TestMigrateIsIdempotent(t *testing.T) {
	db := testDB(t)
	applied, err := db.Migrate(context.Background())
	if err != nil || len(applied) != 0 {
		t.Fatalf("second migrate applied=%v err=%v", applied, err)
	}
}

func insertUser(t *testing.T, db *DB, name string, roles []string) string {
	t.Helper()
	var id string
	h, _ := fastHasher{}.Hash("password1")
	err := db.Pool.QueryRow(context.Background(),
		`INSERT INTO app.users (username, display_name, password_hash, roles) VALUES ($1,$1,$2,$3) RETURNING id::text`,
		name, h, roles).Scan(&id)
	if err != nil {
		t.Fatalf("insert user %s: %v", name, err)
	}
	return id
}

func TestPOActionsAreAppendOnly(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	uid := insertUser(t, db, "creator1", []string{"creator"})

	var poID string
	if err := db.Pool.QueryRow(ctx,
		`INSERT INTO app.purchase_orders (po_number, created_by) VALUES ('PO-1', $1) RETURNING id::text`, uid).Scan(&poID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx,
		`INSERT INTO app.po_actions (po_id, actor_id, action, to_status) VALUES ($1, $2, 'CREATED', 'DRAFT')`, poID, uid); err != nil {
		t.Fatalf("insert action: %v", err)
	}

	for name, sql := range map[string]string{
		"update":   `UPDATE app.po_actions SET comment = 'rewritten'`,
		"delete":   `DELETE FROM app.po_actions`,
		"truncate": `TRUNCATE app.po_actions`,
	} {
		_, err := db.Pool.Exec(ctx, sql)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: err = %v, want append-only rejection", name, err)
		}
	}

	// A PO with history cannot be deleted (FK RESTRICT), so the log can't dangle.
	if _, err := db.Pool.Exec(ctx, `DELETE FROM app.purchase_orders WHERE id = $1`, poID); pgCode(err) != "23503" {
		t.Errorf("delete PO with actions: err = %v, want FK violation", err)
	}

	var n int
	_ = db.Pool.QueryRow(ctx, `SELECT count(*) FROM app.po_actions`).Scan(&n)
	if n != 1 {
		t.Errorf("po_actions rows = %d, want 1", n)
	}
}

func TestConstraints(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	creator := insertUser(t, db, "creator1", []string{"creator"})
	approver := insertUser(t, db, "approver1", []string{"approver"})

	exec := func(sql string, args ...any) error {
		_, err := db.Pool.Exec(ctx, sql, args...)
		return err
	}

	if err := exec(`INSERT INTO app.purchase_orders (po_number, created_by) VALUES ('PO-9', $1)`, creator); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, sql string
		args      []any
		code      string
	}{
		{"duplicate po_number", `INSERT INTO app.purchase_orders (po_number, created_by) VALUES ('PO-9', $1)`, []any{creator}, "23505"},
		{"bad role", `INSERT INTO app.users (username, display_name, password_hash, roles) VALUES ('x_user','x','$2a$x','{admin}')`, nil, "23514"},
		{"no roles", `INSERT INTO app.users (username, display_name, password_hash, roles) VALUES ('y_user','y','$2a$x','{}')`, nil, "23514"},
		{"duplicate username", `INSERT INTO app.users (username, display_name, password_hash, roles) VALUES ('creator1','c','$2a$x','{creator}')`, nil, "23505"},
		{"negative money", `INSERT INTO app.purchase_orders (created_by, document_total_paise) VALUES ($1, -1)`, []any{creator}, "23514"},
		{"delivery before po date", `INSERT INTO app.purchase_orders (created_by, po_date, delivery_date) VALUES ($1, '2026-02-01', '2026-01-01')`, []any{creator}, "23514"},
		{"self review", `UPDATE app.purchase_orders SET status = 'REJECTED', reviewed_by = created_by, reviewed_at = now(), review_comment = 'x' WHERE po_number = 'PO-9'`, nil, "23514"},
		{"draft with review fields", `INSERT INTO app.purchase_orders (created_by, reviewed_by, reviewed_at) VALUES ($1, $2, now())`, []any{creator, approver}, "23514"},
		{"approved without reviewer", `UPDATE app.purchase_orders SET status = 'APPROVED', po_date = '2026-01-01', vendor_name = 'V', submitted_at = now(), pdf_storage_key = 'k', reviewed_at = now() WHERE po_number = 'PO-9'`, nil, "23514"},
		{"incomplete submit", `INSERT INTO app.purchase_orders (created_by, status) VALUES ($1, 'SUBMITTED')`, []any{creator}, "23514"},
		{"bad status", `INSERT INTO app.purchase_orders (created_by, status) VALUES ($1, 'PAID')`, []any{creator}, "23514"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := exec(c.sql, c.args...); pgCode(err) != c.code {
				t.Fatalf("err = %v, want SQLSTATE %s", err, c.code)
			}
		})
	}

	// Multiple drafts without a PO number are allowed (NULLs are distinct).
	for range 2 {
		if err := exec(`INSERT INTO app.purchase_orders (created_by) VALUES ($1)`, creator); err != nil {
			t.Fatalf("draft without po_number: %v", err)
		}
	}

	// Column shape: one BIGINT total, no subtotal/tax, no approver assignment, DATE dates.
	colType := func(col string) string {
		var typ string
		_ = db.Pool.QueryRow(ctx, `SELECT data_type FROM information_schema.columns
			WHERE table_schema='app' AND table_name='purchase_orders' AND column_name=$1`, col).Scan(&typ)
		return typ
	}
	if got := colType("document_total_paise"); got != "bigint" {
		t.Errorf("document_total_paise type = %q", got)
	}
	if got := colType("po_date"); got != "date" {
		t.Errorf("po_date type = %q", got)
	}
	for _, gone := range []string{"subtotal_paise", "tax_paise", "total_paise", "assigned_approver_id"} {
		if got := colType(gone); got != "" {
			t.Errorf("column %s should not exist", gone)
		}
	}
}

// Walks DRAFT -> SUBMITTED -> REJECTED -> edited while REJECTED -> SUBMITTED
// -> APPROVED with the SQL shapes the PO service will use.
func TestRejectEditResubmitLifecycle(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	creator := insertUser(t, db, "creator1", []string{"creator"})
	approver := insertUser(t, db, "approver1", []string{"approver"})
	exec := func(sql string, args ...any) error {
		_, err := db.Pool.Exec(ctx, sql, args...)
		return err
	}
	must := func(step, sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}

	var po string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO app.purchase_orders
		(po_number, vendor_name, po_date, document_total_paise, pdf_storage_key, created_by)
		VALUES ('PO-100', 'Acme', '2026-01-10', 150000, 'pos/x.pdf', $1) RETURNING id::text`, creator).Scan(&po); err != nil {
		t.Fatal(err)
	}
	must("submit", `UPDATE app.purchase_orders SET status='SUBMITTED', submitted_at=now() WHERE id=$1`, po)

	// Rejection needs a non-empty reason on the row...
	if err := exec(`UPDATE app.purchase_orders SET status='REJECTED', reviewed_by=$2, reviewed_at=now(), review_comment='  ' WHERE id=$1`, po, approver); pgCode(err) != "23514" {
		t.Fatalf("blank rejection reason: err = %v", err)
	}
	must("reject", `UPDATE app.purchase_orders SET status='REJECTED', reviewed_by=$2, reviewed_at=now(), review_comment='Wrong GSTIN' WHERE id=$1`, po, approver)
	// ...and in the audit log, where it is kept permanently.
	if err := exec(`INSERT INTO app.po_actions (po_id, actor_id, action, from_status, to_status) VALUES ($1,$2,'REJECTED','SUBMITTED','REJECTED')`, po, approver); pgCode(err) != "23514" {
		t.Fatalf("REJECTED action without comment: err = %v", err)
	}
	must("log reject", `INSERT INTO app.po_actions (po_id, actor_id, action, from_status, to_status, comment) VALUES ($1,$2,'REJECTED','SUBMITTED','REJECTED','Wrong GSTIN')`, po, approver)

	// The creator can edit a REJECTED PO in place, even through incomplete
	// intermediate states, while the rejection reason stays visible.
	must("edit while rejected (incomplete)", `UPDATE app.purchase_orders SET vendor_name='', vendor_gstin='' WHERE id=$1`, po)
	must("edit while rejected (fixed)", `UPDATE app.purchase_orders SET vendor_name='Acme Ltd', vendor_gstin='29ABCDE1234F1Z5' WHERE id=$1`, po)

	// Resubmitting without clearing the old decision is rejected by the DB.
	if err := exec(`UPDATE app.purchase_orders SET status='SUBMITTED', submitted_at=now() WHERE id=$1`, po); pgCode(err) != "23514" {
		t.Fatalf("resubmit keeping stale review fields: err = %v", err)
	}
	// Resubmitting incomplete is rejected too.
	if err := exec(`UPDATE app.purchase_orders SET status='SUBMITTED', submitted_at=now(), vendor_name='',
		reviewed_by=NULL, reviewed_at=NULL, review_comment=NULL WHERE id=$1`, po); pgCode(err) != "23514" {
		t.Fatalf("incomplete resubmit: err = %v", err)
	}
	must("resubmit", `UPDATE app.purchase_orders SET status='SUBMITTED', submitted_at=now(),
		reviewed_by=NULL, reviewed_at=NULL, review_comment=NULL WHERE id=$1`, po)

	var reviewer *string
	_ = db.Pool.QueryRow(ctx, `SELECT reviewed_by::text FROM app.purchase_orders WHERE id=$1`, po).Scan(&reviewer)
	if reviewer != nil {
		t.Fatalf("reviewed_by after resubmit = %v, want NULL", *reviewer)
	}
	var reason string
	_ = db.Pool.QueryRow(ctx, `SELECT comment FROM app.po_actions WHERE po_id=$1 AND action='REJECTED'`, po).Scan(&reason)
	if reason != "Wrong GSTIN" {
		t.Fatalf("rejection reason in history = %q", reason)
	}

	// A different approver approves; the creator could not.
	if err := exec(`UPDATE app.purchase_orders SET status='APPROVED', reviewed_by=created_by, reviewed_at=now() WHERE id=$1`, po); pgCode(err) != "23514" {
		t.Fatalf("self approval: err = %v", err)
	}
	must("approve", `UPDATE app.purchase_orders SET status='APPROVED', reviewed_by=$2, reviewed_at=now() WHERE id=$1`, po, approver)
}

func TestEnsureSeedUserIdempotent(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	h := fastHasher{}
	lead := SeedUser{Username: "lead1", DisplayName: "Team Lead", Password: "password-one",
		Roles: []domain.Role{domain.RoleCreator, domain.RoleApprover}}

	steps := []struct {
		name   string
		mutate func(*SeedUser)
		want   SeedResult
	}{
		{"first run creates", func(*SeedUser) {}, SeedCreated},
		{"second run no-op", func(*SeedUser) {}, SeedUnchanged},
		{"third run no-op", func(*SeedUser) {}, SeedUnchanged},
		{"password change updates", func(s *SeedUser) { s.Password = "password-two" }, SeedUpdated},
		{"then stable again", func(*SeedUser) {}, SeedUnchanged},
		{"role order irrelevant", func(s *SeedUser) { s.Roles = []domain.Role{domain.RoleApprover, domain.RoleCreator} }, SeedUnchanged},
	}
	var hashBefore string
	for _, s := range steps {
		s.mutate(&lead)
		_ = db.Pool.QueryRow(ctx, `SELECT password_hash FROM app.users WHERE username='lead1'`).Scan(&hashBefore)
		got, err := db.EnsureSeedUser(ctx, h, lead)
		if err != nil || got != s.want {
			t.Fatalf("%s: result=%s err=%v, want %s", s.name, got, err, s.want)
		}
		if got == SeedUnchanged {
			var hashAfter string
			_ = db.Pool.QueryRow(ctx, `SELECT password_hash FROM app.users WHERE username='lead1'`).Scan(&hashAfter)
			if hashAfter != hashBefore {
				t.Fatalf("%s: unchanged run rewrote the hash", s.name)
			}
		}
	}

	u, err := db.UserByUsername(ctx, "lead1")
	if err != nil || !u.HasRole(domain.RoleCreator) || !u.HasRole(domain.RoleApprover) || !h.Matches(u.PasswordHash, "password-two") {
		t.Fatalf("final user = %+v err = %v", u, err)
	}
	if _, err := db.UserByID(ctx, "not-a-uuid"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("malformed id: err = %v", err)
	}
}
