package model

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// JobRunnerRetired is the code of a refusal to register or assign a job
// Runner, any Runner but a native agent, once job Runners are retired.
const JobRunnerRetired = "job_runner_retired"

func (d *databaser) JobRunnersRetired(ctx context.Context, optionalTx Tx) (bool, error) {
	var retired bool
	err := d.txOrDb(optionalTx).QueryRowContext(ctx, `SELECT job_runners_retired FROM installation_maintenance WHERE singleton`).Scan(&retired)
	return retired, err
}

// jobRunnerRetirementLimit bounds each list of the preview.
const jobRunnerRetirementLimit = 1000

// JobRunnerRetirement is what retiring job Runners leaves, by organization:
// its job Runners and every Environment that is not Native-first.
type JobRunnerRetirement struct {
	Organizations []JobRunnerRetirementOrganization `json:"organizations"`
	// Truncated says that a list reached its bound and lacks rows.
	Truncated bool `json:"truncated"`
}

type JobRunnerRetirementOrganization struct {
	OrgID        string                `json:"org_id"`
	JobRunners   []RetiringJobRunner   `json:"job_runners"`
	Environments []RetiringEnvironment `json:"environments"`
}

type RetiringJobRunner struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Environments counts the Environments the Runner is assigned to.
	Environments int64 `json:"environments"`
}

// RetiringEnvironment is not Native-first. Without a Runner it adopts its
// native agent on its next deploy; with one it needs a hand-over.
type RetiringEnvironment struct {
	ProjectID string  `json:"project_id"`
	EnvID     string  `json:"env_id"`
	RunnerID  *string `json:"runner_id"`
}

func ReadJobRunnerRetirement(ctx context.Context, db Databaser) (*JobRunnerRetirement, error) {
	// One snapshot, so that the counts agree with the Environments listed.
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	out := &JobRunnerRetirement{Organizations: []JobRunnerRetirementOrganization{}}
	organizations := map[string]*JobRunnerRetirementOrganization{}
	organization := func(id string) *JobRunnerRetirementOrganization {
		if organizations[id] == nil {
			organizations[id] = &JobRunnerRetirementOrganization{OrgID: id, JobRunners: []RetiringJobRunner{}, Environments: []RetiringEnvironment{}}
		}
		return organizations[id]
	}
	runnersTruncated, err := scanBounded(ctx, tx, `SELECT org_id,id,type,(SELECT count(*) FROM envs e WHERE e.org_id=r.org_id AND e.runner_id=r.id)
 FROM runners r WHERE type<>'native-agent' ORDER BY org_id,id LIMIT $1`, func(rows *sql.Rows) error {
		var org string
		var runner RetiringJobRunner
		if err := rows.Scan(&org, &runner.ID, &runner.Type, &runner.Environments); err != nil {
			return err
		}
		o := organization(org)
		o.JobRunners = append(o.JobRunners, runner)
		return nil
	})
	if err != nil {
		return nil, err
	}
	environmentsTruncated, err := scanBounded(ctx, tx, `SELECT org_id,project_id,id,runner_id FROM envs WHERE NOT native_first_eligible ORDER BY org_id,project_id,id LIMIT $1`, func(rows *sql.Rows) error {
		var org string
		var env RetiringEnvironment
		if err := rows.Scan(&org, &env.ProjectID, &env.EnvID, &env.RunnerID); err != nil {
			return err
		}
		o := organization(org)
		o.Environments = append(o.Environments, env)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Truncated = runnersTruncated || environmentsTruncated
	for _, o := range organizations {
		out.Organizations = append(out.Organizations, *o)
	}
	slices.SortFunc(out.Organizations, func(a, b JobRunnerRetirementOrganization) int { return strings.Compare(a.OrgID, b.OrgID) })
	return out, nil
}

// scanBounded scans at most jobRunnerRetirementLimit rows of query and
// reports whether there were more.
func scanBounded(ctx context.Context, tx Tx, query string, scan func(*sql.Rows) error) (bool, error) {
	rows, err := tx.QueryContext(ctx, query, jobRunnerRetirementLimit+1)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	for n := 0; rows.Next(); n++ {
		if n == jobRunnerRetirementLimit {
			return true, nil
		}
		if err := scan(rows); err != nil {
			return false, err
		}
	}
	return false, rows.Err()
}
