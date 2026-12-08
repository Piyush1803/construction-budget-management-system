package db_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/piyush1803/construction-budget-management-system/internal/db"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// inTx runs fn in a transaction that is always rolled back, so constraint
// tests leave no data behind.
func inTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx)) {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	fn(tx)
}

// mustFail runs sql inside a savepoint and expects an error mentioning want.
func mustFail(t *testing.T, tx pgx.Tx, want, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sp.Exec(ctx, sql, args...)
	_ = sp.Rollback(ctx)
	if err == nil {
		t.Fatalf("expected failure (%s) but statement succeeded: %s", want, sql)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got: %v", want, err)
	}
}

func scalar[T any](t *testing.T, tx pgx.Tx, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func TestSchemaKeepsProjectsApart(t *testing.T) {
	pool := testPool(t)
	inTx(t, pool, func(tx pgx.Tx) {
		org := scalar[string](t, tx, `SELECT id::text FROM orgs ORDER BY created_at LIMIT 1`)
		pA := scalar[string](t, tx, `INSERT INTO projects (org_id, code, name) VALUES ($1, 'SCHEMA-A', 'A') RETURNING id::text`, org)
		pB := scalar[string](t, tx, `INSERT INTO projects (org_id, code, name) VALUES ($1, 'SCHEMA-B', 'B') RETURNING id::text`, org)
		headA := scalar[string](t, tx, `INSERT INTO cost_heads (project_id, code, name) VALUES ($1, 'SS', 'Superstructure') RETURNING id::text`, pA)

		// A BOQ item in project B cannot hang off project A's cost head.
		mustFail(t, tx, "foreign key", `INSERT INTO boq_items (project_id, cost_head_id, code, description, unit, qty, rate_paise, amount_paise)
			VALUES ($1, $2, 'X', 'x', 'cum', 1, 100, 100)`, pB, headA)

		// The same insert in project A works.
		itemA := scalar[string](t, tx, `INSERT INTO boq_items (project_id, cost_head_id, code, description, unit, qty, rate_paise, amount_paise)
			VALUES ($1, $2, 'SS-01', 'RCC M25', 'cum', 1150.000, 900000, 1035000000) RETURNING id::text`, pA, headA)

		// Quantities keep 3 decimals exactly.
		if q := scalar[string](t, tx, `SELECT qty::text FROM boq_items WHERE id = $1`, itemA); q != "1150.000" {
			t.Fatalf("qty stored as %s", q)
		}

		// A cost head cannot have a parent in another project.
		headB := scalar[string](t, tx, `INSERT INTO cost_heads (project_id, code, name) VALUES ($1, 'EW', 'Earthwork') RETURNING id::text`, pB)
		mustFail(t, tx, "foreign key", `UPDATE cost_heads SET parent_id = $1 WHERE id = $2`, headA, headB)
	})
}

func TestSchemaMoneyRules(t *testing.T) {
	pool := testPool(t)
	inTx(t, pool, func(tx pgx.Tx) {
		org := scalar[string](t, tx, `SELECT id::text FROM orgs ORDER BY created_at LIMIT 1`)
		p := scalar[string](t, tx, `INSERT INTO projects (org_id, code, name) VALUES ($1, 'SCHEMA-M', 'M') RETURNING id::text`, org)
		h1 := scalar[string](t, tx, `INSERT INTO cost_heads (project_id, code, name) VALUES ($1, 'H1', 'One') RETURNING id::text`, p)
		h2 := scalar[string](t, tx, `INSERT INTO cost_heads (project_id, code, name, is_contingency) VALUES ($1, 'CT', 'Contingency', true) RETURNING id::text`, p)

		// net payable must equal taxable + GST - TDS - retention - other deductions.
		mustFail(t, tx, "cost_entries_check", `INSERT INTO cost_entries (project_id, cost_head_id, kind, entry_date, taxable_paise, gst_paise, tds_paise, net_payable_paise, client_uuid)
			VALUES ($1, $2, 'bill', '2026-12-01', 100000, 18000, 1000, 118000, gen_random_uuid())`, p, h1)
		_ = scalar[string](t, tx, `INSERT INTO cost_entries (project_id, cost_head_id, kind, entry_date, taxable_paise, gst_paise, tds_paise, net_payable_paise, client_uuid)
			VALUES ($1, $2, 'bill', '2026-12-01', 100000, 18000, 1000, 117000, gen_random_uuid()) RETURNING id::text`, p, h1)

		// The same client_uuid twice (a double-tapped submit) is rejected.
		cu := scalar[string](t, tx, `SELECT gen_random_uuid()::text`)
		_ = scalar[string](t, tx, `INSERT INTO cost_entries (project_id, cost_head_id, kind, entry_date, taxable_paise, net_payable_paise, client_uuid)
			VALUES ($1, $2, 'expense', '2026-12-01', 500, 500, $3) RETURNING id::text`, p, h1, cu)
		mustFail(t, tx, "duplicate key", `INSERT INTO cost_entries (project_id, cost_head_id, kind, entry_date, taxable_paise, net_payable_paise, client_uuid)
			VALUES ($1, $2, 'expense', '2026-12-01', 500, 500, $3)`, p, h1, cu)

		// An RA bill needs its RA bill number.
		mustFail(t, tx, "cost_entries_check", `INSERT INTO cost_entries (project_id, cost_head_id, kind, entry_date, taxable_paise, net_payable_paise, client_uuid)
			VALUES ($1, $2, 'ra_bill', '2026-12-01', 500, 500, gen_random_uuid())`, p, h1)

		// Transfers move a positive amount between two different heads; reasons are mandatory.
		mustFail(t, tx, "budget_changes_check", `INSERT INTO budget_changes (project_id, type, from_cost_head_id, to_cost_head_id, amount_paise, reason)
			VALUES ($1, 'transfer', $2, $2, 1000, 'same head')`, p, h1)
		mustFail(t, tx, "budget_changes_check", `INSERT INTO budget_changes (project_id, type, from_cost_head_id, to_cost_head_id, amount_paise, reason)
			VALUES ($1, 'transfer', $2, $3, -1000, 'negative')`, p, h2, h1)
		mustFail(t, tx, "budget_changes_reason_check", `INSERT INTO budget_changes (project_id, type, to_cost_head_id, amount_paise, reason)
			VALUES ($1, 'variation', $2, 1000, '')`, p, h1)
		_ = scalar[string](t, tx, `INSERT INTO budget_changes (project_id, type, from_cost_head_id, to_cost_head_id, amount_paise, reason)
			VALUES ($1, 'transfer', $2, $3, 500000, 'steel escalation') RETURNING id::text`, p, h2, h1)

		// Alert thresholds must be ordered: warn <= high <= 100.
		mustFail(t, tx, "cost_heads_check", `UPDATE cost_heads SET warn_pct = 96, high_pct = 95 WHERE id = $1`, h1)
	})
}

func TestUpdatedAtTrigger(t *testing.T) {
	pool := testPool(t)
	inTx(t, pool, func(tx pgx.Tx) {
		org := scalar[string](t, tx, `SELECT id::text FROM orgs ORDER BY created_at LIMIT 1`)
		p := scalar[string](t, tx, `INSERT INTO projects (org_id, code, name, updated_at) VALUES ($1, 'SCHEMA-U', 'U', now() - interval '1 day') RETURNING id::text`, org)
		_, err := tx.Exec(context.Background(), `UPDATE projects SET name = 'U2' WHERE id = $1`, p)
		if err != nil {
			t.Fatal(err)
		}
		// now() is the transaction start time, so the trigger sets updated_at = now().
		if fresh := scalar[bool](t, tx, `SELECT updated_at = now() FROM projects WHERE id = $1`, p); !fresh {
			t.Fatal("updated_at was not refreshed by the trigger")
		}
	})
}
