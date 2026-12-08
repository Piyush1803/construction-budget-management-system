package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
)

// inTx runs fn in one transaction: the change and its audit row commit
// together or not at all.
func (s *Server) inTx(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// auditEntry describes one change for the audit log. Before and After are
// row snapshots (nil for create and delete respectively).
type auditEntry struct {
	OrgID     uuid.UUID
	ProjectID uuid.UUID
	Entity    string
	EntityID  uuid.UUID
	Action    string
	Reason    string
	Before    any
	After     any
}

func writeAudit(ctx context.Context, q *dbgen.Queries, e auditEntry) error {
	before, err := snapshot(e.Before)
	if err != nil {
		return err
	}
	after, err := snapshot(e.After)
	if err != nil {
		return err
	}
	var userID uuid.NullUUID
	if u := currentUser(ctx); u != nil {
		userID = uuid.NullUUID{UUID: u.ID, Valid: true}
	}
	return q.InsertAudit(ctx, dbgen.InsertAuditParams{
		OrgID:     e.OrgID,
		ProjectID: uuid.NullUUID{UUID: e.ProjectID, Valid: e.ProjectID != uuid.Nil},
		UserID:    userID,
		Entity:    e.Entity,
		EntityID:  e.EntityID,
		Action:    e.Action,
		Reason:    e.Reason,
		Before:    before,
		After:     after,
	})
}

func snapshot(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

// audit records a change to a row of the current project.
func audit(r *http.Request, q *dbgen.Queries, entity string, id uuid.UUID, action string, before, after any) error {
	pa := currentProject(r.Context())
	return writeAudit(r.Context(), q, auditEntry{
		OrgID: pa.Project.OrgID, ProjectID: pa.Project.ID,
		Entity: entity, EntityID: id, Action: action, Before: before, After: after,
	})
}

// pgCode returns the SQLSTATE of a Postgres error, or "".
func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

const (
	pgUniqueViolation     = "23505"
	pgForeignKeyViolation = "23503"
	pgCheckViolation      = "23514"
)

// errInvalid is returned from a transaction to report a user error, not a fault.
type errInvalid struct{ msg string }

func (e errInvalid) Error() string { return e.msg }

func invalid(msg string) error { return errInvalid{msg} }

// userMessage turns a known user-caused error into a message for the form.
// ok is false for real faults, which must be logged as server errors.
func userMessage(err error, unique, inUse string) (msg string, ok bool) {
	var ei errInvalid
	switch {
	case errors.As(err, &ei):
		return ei.msg, true
	case errors.Is(err, pgx.ErrNoRows):
		return "That item no longer exists. Reload the page.", true
	case pgCode(err) == pgUniqueViolation:
		return unique, true
	case pgCode(err) == pgForeignKeyViolation:
		return inUse, true
	case pgCode(err) == pgCheckViolation:
		return "Those values are not allowed. Check the numbers and try again.", true
	}
	return "", false
}

// pathID parses a {name} path value as a uuid.
func pathID(r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	return id, err == nil
}

// formUUID reads an optional uuid form field. ok is false when the field is
// set but is not a uuid.
func formUUID(r *http.Request, field string) (id uuid.NullUUID, ok bool) {
	v := strings.TrimSpace(r.PostFormValue(field))
	if v == "" {
		return uuid.NullUUID{}, true
	}
	u, err := uuid.Parse(v)
	if err != nil {
		return uuid.NullUUID{}, false
	}
	return uuid.NullUUID{UUID: u, Valid: true}, true
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// parseForm limits the body and parses it; forms here are small.
func parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	return r.ParseForm() == nil
}

func field(r *http.Request, name string) string { return strings.TrimSpace(r.PostFormValue(name)) }

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
