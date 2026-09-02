// Command platform-admin is a standalone operator CLI to manage platform admins
// out-of-band (TM-004 Phase B). It grants, revokes, and lists the ops-managed
// platform:system#admin@user authority directly against SpiceDB, and records
// every mutation to the audit log.
//
// This tool is intentionally NOT wired into the HTTP server: platform admin is
// granted out-of-band, never via a request path. It REQUIRES privileged operator
// credentials that normal application sessions never have:
//
//   - a SpiceDB write token (CHATPLATFORM_SPICEDB_ENDPOINT / _TOKEN / _INSECURE), and
//   - direct database access (CHATPLATFORM_DB_* — the same vars the server uses)
//     so the audit row can be persisted.
//
// Usage:
//
//	platform-admin grant  <user-uuid>
//	platform-admin revoke <user-uuid>
//	platform-admin list
//
// The audit actor is taken from CHATPLATFORM_OPERATOR_ID if set, otherwise
// "operator:<OS user>"; the actor type is "operator".
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/authz/adminctl"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/rebac"
)

const usage = `platform-admin — manage platform admins out-of-band (TM-004)

Usage:
  platform-admin grant  <user-uuid>   grant platform admin to a user
  platform-admin revoke <user-uuid>   revoke platform admin from a user
  platform-admin list                 list the effective platform-admin authority

Requires privileged operator credentials (SpiceDB write token + database access)
via the same CHATPLATFORM_SPICEDB_* and CHATPLATFORM_DB_* env vars the server uses.
Audit actor: CHATPLATFORM_OPERATOR_ID, else operator:<OS user>.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "platform-admin:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("missing subcommand")
	}

	cmd := args[0]
	switch cmd {
	case "grant", "revoke":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, usage)
			return fmt.Errorf("%s requires exactly one <user-uuid> argument", cmd)
		}
	case "list":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage)
			return fmt.Errorf("list takes no arguments")
		}
	case "-h", "--help", "help":
		fmt.Fprint(os.Stdout, usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown subcommand %q", cmd)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	checker, err := rebac.NewClient(cfg.SpiceDB.Endpoint, cfg.SpiceDB.Token, cfg.SpiceDB.Insecure)
	if err != nil {
		return fmt.Errorf("connect to SpiceDB: %w", err)
	}

	// list is read-only and needs no audit trail or database; skip the DB
	// connection so an operator can inspect the authority even if Postgres is
	// unavailable.
	if cmd == "list" {
		entries, err := adminctl.List(ctx, checker)
		if err != nil {
			return err
		}
		for _, line := range adminctl.FormatList(entries) {
			fmt.Println(line)
		}
		return nil
	}

	// Mutations require the audit database. Connect and build a synchronous
	// AuditFunc so the audit row is committed before this short-lived process
	// exits (see auditFunc).
	pool, err := db.NewPool(ctx, db.ConnString(
		cfg.DB.Host,
		strconv.Itoa(cfg.DB.Port),
		cfg.DB.Name,
		cfg.DB.User,
		cfg.DB.Password,
		cfg.DB.SSLMode,
	))
	if err != nil {
		return fmt.Errorf("connect to database (needed for audit): %w", err)
	}
	defer pool.Close()

	store := audit.NewStore(pool.Pool)
	actorID, actorType := operatorIdentity()
	auditErr := new(error)
	af := auditFunc(ctx, store, actorID, actorType, auditErr)

	switch cmd {
	case "grant":
		if err := adminctl.Grant(ctx, checker, af, args[1]); err != nil {
			return err
		}
		if *auditErr != nil {
			return fmt.Errorf("granted platform admin but FAILED to write audit row: %w", *auditErr)
		}
		fmt.Printf("granted platform admin to user:%s (actor %s)\n", args[1], actorID)
	case "revoke":
		if err := adminctl.Revoke(ctx, checker, af, args[1]); err != nil {
			return err
		}
		if *auditErr != nil {
			return fmt.Errorf("revoked platform admin but FAILED to write audit row: %w", *auditErr)
		}
		fmt.Printf("revoked platform admin from user:%s (actor %s)\n", args[1], actorID)
	}
	return nil
}

// auditFunc returns an AuditFunc that writes the audit event SYNCHRONOUSLY via
// audit.Store.Insert (a single blocking SQL INSERT). A short-lived CLI cannot
// rely on audit.Logger's async, best-effort background writer — its buffer may
// not flush before the process exits. Insert commits the row inline, so a
// successful mutation always leaves a durable audit trail; any insert error is
// captured in outErr for the caller to surface as a hard failure.
func auditFunc(ctx context.Context, store *audit.Store, actorID, actorType string, outErr *error) adminctl.AuditFunc {
	return func(action, resourceID string, detail map[string]any) {
		var raw json.RawMessage
		if detail != nil {
			b, err := json.Marshal(detail)
			if err != nil {
				*outErr = fmt.Errorf("marshal audit detail: %w", err)
				return
			}
			raw = b
		}
		ev := &audit.Event{
			Timestamp:    time.Now(),
			ActorID:      actorID,
			ActorType:    actorType,
			Action:       action,
			ResourceType: "platform",
			ResourceID:   resourceID,
			Detail:       raw,
		}
		if err := store.Insert(ctx, ev); err != nil {
			*outErr = fmt.Errorf("insert audit event: %w", err)
		}
	}
}

// operatorIdentity derives the audit actor for this CLI invocation. It prefers
// CHATPLATFORM_OPERATOR_ID (e.g. a ticket or SSO identity) and otherwise falls
// back to "operator:<OS user>".
func operatorIdentity() (actorID, actorType string) {
	if id := os.Getenv("CHATPLATFORM_OPERATOR_ID"); id != "" {
		return id, "operator"
	}
	user := os.Getenv("USER")
	if user == "" {
		user = "unknown"
	}
	return "operator:" + user, "operator"
}
