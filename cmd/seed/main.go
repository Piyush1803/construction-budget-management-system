// Command seed loads deterministic demo data. Safe to re-run: every write is
// an upsert. Week 1 seeds the logins and projects; the cost data and the
// stories in SEED_STORIES.md arrive in Week 7.
//
// Needs DATABASE_URL and SEED_PASSWORD (the password for every demo login).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
)

type demoUser struct {
	email, name string
	admin       bool
}

var users = []demoUser{
	{"admin@cbms.demo", "Demo Admin", true},
	{"owner@cbms.demo", "Rajesh Malhotra (Owner)", false},
	{"pm@cbms.demo", "Sunita Verma (PM)", false},
	{"supervisor@cbms.demo", "Ramesh Yadav (Supervisor)", false},
}

type demoProject struct {
	code, name, location string
	members              map[string]auth.Role // email -> role
}

var projects = []demoProject{
	{
		code: "AH", name: "Aravali Heights", location: "Sector 8x, Gurugram",
		members: map[string]auth.Role{
			"owner@cbms.demo": auth.RoleOwner, "pm@cbms.demo": auth.RolePM, "supervisor@cbms.demo": auth.RoleSupervisor,
		},
	},
	{
		// The supervisor is deliberately not a member: the demo shows a 403.
		code: "SV", name: "Sohna Villas", location: "Sohna Road, Gurugram",
		members: map[string]auth.Role{"owner@cbms.demo": auth.RoleOwner, "pm@cbms.demo": auth.RolePM},
	},
}

func main() {
	if err := run(context.Background()); err != nil {
		slog.Error("seed failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dsn, password := os.Getenv("DATABASE_URL"), os.Getenv("SEED_PASSWORD")
	if dsn == "" || len(password) < 8 {
		return errors.New("set DATABASE_URL and SEED_PASSWORD (at least 8 characters)")
	}
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		org, err := q.FirstOrg(ctx)
		if err != nil {
			return fmt.Errorf("load org: %w", err)
		}

		ids := map[string]uuid.UUID{}
		for _, du := range users {
			hash, err := auth.HashPassword(password)
			if err != nil {
				return err
			}
			u, err := q.UpsertUser(ctx, dbgen.UpsertUserParams{
				OrgID: org.ID, Name: du.name, Email: du.email, PasswordHash: hash, IsAdmin: du.admin,
			})
			if err != nil {
				return fmt.Errorf("user %s: %w", du.email, err)
			}
			ids[du.email] = u.ID
		}

		for _, dp := range projects {
			p, err := q.UpsertProjectByCode(ctx, dbgen.UpsertProjectByCodeParams{
				OrgID: org.ID, Code: dp.code, Name: dp.name, Location: dp.location,
				StartDate: pgtype.Date{}, EndDate: pgtype.Date{},
			})
			if err != nil {
				return fmt.Errorf("project %s: %w", dp.code, err)
			}
			for email, role := range dp.members {
				if err := q.UpsertProjectMember(ctx, dbgen.UpsertProjectMemberParams{
					ProjectID: p.ID, UserID: ids[email], Role: string(role),
				}); err != nil {
					return fmt.Errorf("member %s on %s: %w", email, dp.code, err)
				}
			}
		}

		fmt.Println("Seeded. Demo logins (password = SEED_PASSWORD):")
		for _, du := range users {
			fmt.Printf("  %-22s %s\n", du.email, du.name)
		}
		return nil
	})
}
