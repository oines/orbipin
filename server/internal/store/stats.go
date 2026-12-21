package store

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Stats contains counts, ratios and reporting boundaries only. There are no
// names, workspace IDs, script inputs or per-device timestamps in the result.
type Stats struct {
	Product  counts           `json:"product"`
	Ops      map[string]int64 `json:"ops"`
	AsOf     time.Time        `json:"as_of_utc"`
	Accounts struct {
		SignedIn                  int64 `json:"signed_in"`
		IssuedAgent               int64 `json:"issued_agent"`
		AuthenticatedAgent        int64 `json:"authenticated_agent"`
		AuthenticatedAgentAndCard int64 `json:"authenticated_agent_and_card"`
		ActiveCard                int64 `json:"active_card"`
		DeviceRequest24h          int64 `json:"device_request_24h"`
	} `json:"accounts"`
	Activation struct {
		Eligible  int64    `json:"observed_for_24h"`
		FirstCard int64    `json:"first_card_within_24h"`
		Ratio     *float64 `json:"ratio"`
	} `json:"activation"`
	Queue struct {
		JobsDue          int64 `json:"jobs_due"`
		OldestDueSeconds int64 `json:"oldest_job_due_seconds"`
		ExpiredLeases    int64 `json:"expired_leases"`
		PushesDue        int64 `json:"pushes_due"`
	} `json:"queue"`
	Window struct {
		From                     time.Time `json:"from_utc"`
		Until                    time.Time `json:"until_utc"`
		NewAccounts              int64     `json:"new_accounts"`
		FirstCardAccounts        int64     `json:"first_card_accounts"`
		SuccessfulJobAccounts    int64     `json:"successful_job_accounts"`
		SuccessfulActionAccounts int64     `json:"successful_action_accounts"`
		LiveActivityAccounts     int64     `json:"live_activity_registered_accounts"`
		Jobs                     struct {
			Done    int64    `json:"done"`
			Failed  int64    `json:"failed"`
			Skipped int64    `json:"skipped"`
			Success *float64 `json:"success_ratio"`
		} `json:"jobs"`
		Push struct {
			Accepted   int64    `json:"accepted"`
			Failed     int64    `json:"failed"`
			Skipped    int64    `json:"skipped"`
			Acceptance *float64 `json:"acceptance_ratio"`
		} `json:"apns_attempts"`
	} `json:"window"`
}

//go:embed stats.sql
var statsSQL string

// ReadStats uses the same unprivileged DB identity as the application, but
// never opens the migration path, decrypts anything, or bypasses tenant RLS.
func ReadStats(ctx context.Context, dsn string, yesterday bool) (Stats, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || dsn == "" {
		return Stats{}, errors.New("invalid database configuration")
	}
	cfg.RuntimeParams["search_path"] = "public"
	cfg.RuntimeParams["statement_timeout"] = "10000"
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return Stats{}, errors.New("cannot connect to reporting database")
	}
	defer conn.Close(context.Background())
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return Stats{}, errors.New("cannot start read-only transaction")
	}
	defer tx.Rollback(context.Background())

	var bypass bool
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT rolsuper OR rolbypassrls, transaction_timestamp() FROM pg_roles WHERE rolname=current_user").Scan(&bypass, &now); err != nil || bypass {
		return Stats{}, errors.New("reporting requires a role without SUPERUSER or BYPASSRLS")
	}
	rows, err := tx.Query(ctx, "SELECT workspace_id FROM accounts")
	if err != nil {
		return Stats{}, errors.New("cannot read account directory")
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return Stats{}, errors.New("incomplete account directory")
	}
	report := Stats{AsOf: now.UTC().Truncate(time.Millisecond)}
	w := &report.Window
	w.Until = report.AsOf
	if yesterday {
		w.Until = w.Until.Truncate(24 * time.Hour)
	}
	w.From = w.Until.Add(-24 * time.Hour)
	product, err := newRollup(ctx, tx, report.AsOf.UnixMilli())
	if err != nil {
		return Stats{}, errors.New("cannot read product epoch, check migrations")
	}
	report.Ops, err = readOps(ctx, tx, w.From, w.Until)
	if err != nil {
		return Stats{}, err
	}
	for _, id := range ids {
		if _, err = tx.Exec(ctx, "SELECT set_config('orbipin.workspace', $1, true)", id); err != nil {
			return Stats{}, errors.New("cannot bind reporting scope")
		}
		if err := product.read(ctx, tx, id); err != nil {
			return Stats{}, errors.New("cannot read product aggregates, check schema and role")
		}
		row := tx.QueryRow(ctx, statsSQL, id, report.AsOf.UnixMilli(), w.From.UnixMilli(), w.Until.UnixMilli())
		if err := report.include(row); err != nil {
			return Stats{}, errors.New("cannot read aggregate counts, check schema and role")
		}
	}
	report.Product = product.finish()
	report.Activation.Ratio = ratio(report.Activation.FirstCard, report.Activation.Eligible)
	w.Jobs.Success = ratio(w.Jobs.Done, w.Jobs.Done+w.Jobs.Failed)
	w.Push.Acceptance = ratio(w.Push.Accepted, w.Push.Accepted+w.Push.Failed)
	return report, nil
}

func ratio(n, total int64) *float64 {
	if total == 0 {
		return nil
	}
	v := float64(n) / float64(total)
	return &v
}

func (r *Stats) include(row pgx.Row) error {
	var signed, issued, used, published, active, contacted bool
	var eligible, activated, newAccount, firstCard, action, live bool
	var due, oldest, expired, pushes, done, failed, skipped, accepted, rejected, unsent int64
	if err := row.Scan(&signed, &issued, &used, &published, &active, &contacted,
		&eligible, &activated, &newAccount, &firstCard, &action, &live,
		&due, &oldest, &expired, &pushes, &done, &failed, &skipped, &accepted, &rejected, &unsent); err != nil {
		return err
	}
	count := func(p bool, n *int64) {
		if p {
			(*n)++
		}
	}
	a, w, q := &r.Accounts, &r.Window, &r.Queue
	count(signed, &a.SignedIn)
	count(signed && issued, &a.IssuedAgent)
	count(signed && used, &a.AuthenticatedAgent)
	count(signed && used && published, &a.AuthenticatedAgentAndCard)
	count(active, &a.ActiveCard)
	count(contacted, &a.DeviceRequest24h)
	count(eligible, &r.Activation.Eligible)
	count(eligible && activated, &r.Activation.FirstCard)
	count(newAccount, &w.NewAccounts)
	count(firstCard, &w.FirstCardAccounts)
	count(done > 0, &w.SuccessfulJobAccounts)
	count(action, &w.SuccessfulActionAccounts)
	count(live, &w.LiveActivityAccounts)
	q.JobsDue += due
	q.OldestDueSeconds = max(q.OldestDueSeconds, oldest)
	q.ExpiredLeases += expired
	q.PushesDue += pushes
	w.Jobs.Done += done
	w.Jobs.Failed += failed
	w.Jobs.Skipped += skipped
	w.Push.Accepted += accepted
	w.Push.Failed += rejected
	w.Push.Skipped += unsent
	return nil
}
