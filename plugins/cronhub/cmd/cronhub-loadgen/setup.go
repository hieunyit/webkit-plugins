package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/google/uuid"
)

const (
	password  = "Load-Passw0rd-12345"
	scopeKind = "cronhub_group"
)

// fixture is what setup leaves behind: the two humans (author and approver), the workspace and the fleet.
type fixture struct {
	admin, reviewer *adminSession
	scopeID         string
	env             string
	runners         []*fakeRunner
	jobs            []jobInfo
	par             int // concurrent admin writes
}

type jobInfo struct {
	ID       string
	Slug     string
	Schedule string
	Targets  []string
	Version  int64
	Kind     string
}

func (f *fixture) scopeQuery() string { return "?scope_id=" + f.scopeID }

// bootstrap creates the workspace as an operator would: two invited humans (so nobody approves their own revision),
// a group (the scope), a runner role, one service account per fake host and one runner binding per host.
func bootstrap(ctx context.Context, c *cfg, w *world, hosts int, prof func(int) profile) (*fixture, error) {
	f := &fixture{env: "dev", par: max(1, min(8, c.setupPar))}
	var err error
	if f.admin, err = newAdminSession(c.endpoints[0], c.ca); err != nil {
		return nil, err
	}
	if f.reviewer, err = newAdminSession(c.endpoints[0], c.ca); err != nil {
		return nil, err
	}
	if err = f.admin.accept(ctx, c.inviteAdmin, password, "Load admin"); err != nil {
		return nil, fmt.Errorf("admin: %w", err)
	}
	if err = f.reviewer.accept(ctx, c.inviteReviewer, password, "Load reviewer"); err != nil {
		return nil, fmt.Errorf("reviewer: %w", err)
	}
	if err = f.admin.elevate(ctx); err != nil {
		return nil, err
	}
	if err = f.reviewer.elevate(ctx); err != nil {
		return nil, err
	}
	var group struct {
		ID string `json:"id"`
	}
	res, err := f.admin.okRetry(ctx, "POST", "/groups", map[string]string{"name": "Load CronHub group"}, nil)
	if err != nil {
		return nil, err
	}
	if err = res.decode(&group); err != nil {
		return nil, err
	}
	f.scopeID = group.ID
	scope := map[string]string{"module": "cronhub", "type": scopeKind, "id": group.ID}
	var role struct {
		ID string `json:"id"`
	}
	res, err = f.admin.okRetry(ctx, "POST", "/roles", map[string]any{"name": "Load CronHub runner identity", "permissions": []string{"cronhub:runner"}}, nil)
	if err != nil {
		return nil, err
	}
	if err = res.decode(&role); err != nil {
		return nil, err
	}

	f.runners = make([]*fakeRunner, hosts)
	errs := make(chan error, hosts)
	sem := make(chan struct{}, max(1, c.setupPar))
	var wg sync.WaitGroup
	for i := 0; i < hosts; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			name := fmt.Sprintf("load-%04d", i)
			var sa struct {
				ID string `json:"id"`
			}
			res, e := f.admin.okRetry(ctx, "POST", "/service-accounts", map[string]string{"name": name, "owner_user_id": f.admin.userID}, nil)
			if e == nil {
				e = res.decode(&sa)
			}
			if e == nil {
				_, e = f.admin.okRetry(ctx, "POST", "/role-bindings", map[string]any{"subject_type": "service_account", "subject_id": sa.ID, "role_id": role.ID, "scope": scope}, nil)
			}
			var created struct {
				ID    string `json:"id"`
				Token string `json:"enrollment_token"`
			}
			if e == nil {
				res, e = f.admin.okRetry(ctx, "POST", "/cronhub/runners"+f.scopeQuery(), map[string]string{"env": f.env, "name": name, "service_account_id": sa.ID, "reason": "load: bind fake host"}, nil)
			}
			if e == nil {
				e = res.decode(&created)
			}
			if e != nil {
				errs <- fmt.Errorf("host %d: %w", i, e)
				return
			}
			r := newFake(w, i, prof(i), created.ID, f.scopeID, f.env, created.Token)
			if e = r.enroll(ctx, c.ca); e != nil {
				errs <- e
				return
			}
			f.runners[i] = r
		}(i)
	}
	wg.Wait()
	close(errs)
	if e := <-errs; e != nil {
		return nil, e
	}
	return f, nil
}

func (f *fixture) setCatalog(ctx context.Context) error {
	res, err := f.admin.okRetry(ctx, "GET", "/cronhub/settings"+f.scopeQuery(), nil, nil)
	if err != nil {
		return err
	}
	var s struct {
		Version int64 `json:"version"`
	}
	if err = res.decode(&s); err != nil {
		return err
	}
	_, err = f.admin.okRetry(ctx, "PATCH", "/cronhub/settings"+f.scopeQuery(), map[string]any{
		"catalog_id": "load-echo", "catalog_version": "1", "policy_id": "load-policy", "policy_version": "1",
		"reason": "load: allow the simulated task",
	}, map[string]string{"Content-Type": "application/merge-patch+json", "If-Match": fmt.Sprintf("\"v%d\"", s.Version), "Idempotency-Key": uuid.NewString()})
	return err
}

// createJobs builds the job mix and has the second human approve and publish each revision.
//   - burst: every host in the same minute (jobs of at most 125 targets, the API limit is 128) every 5 minutes
//   - fan-out: 10 % of the hosts every 2 minutes
//   - steady: single-host jobs, one per 10 % of the hosts, every minute
func (f *fixture) createJobs(ctx context.Context) error {
	ids := make([]string, len(f.runners))
	for i, r := range f.runners {
		ids[i] = r.id
	}
	var plan []jobInfo
	for i := 0; i*125 < len(ids); i++ {
		plan = append(plan, jobInfo{Slug: fmt.Sprintf("burst-%02d", i), Schedule: "*/5 * * * *", Targets: ids[i*125 : min((i+1)*125, len(ids))], Kind: "burst"})
	}
	fan := max(1, len(ids)/10)
	plan = append(plan, jobInfo{Slug: "fanout-10pct", Schedule: "*/2 * * * *", Targets: ids[:fan], Kind: "fanout"})
	for i := 0; i < fan; i++ {
		// Spread the single-host jobs over the fleet rather than over the first tenth.
		plan = append(plan, jobInfo{Slug: fmt.Sprintf("steady-%04d", i), Schedule: "* * * * *", Targets: []string{ids[(i*10+3)%len(ids)]}, Kind: "steady"})
	}
	out := make([]jobInfo, len(plan))
	errs := make(chan error, len(plan))
	sem := make(chan struct{}, f.par)
	var wg sync.WaitGroup
	for i := range plan {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			j := plan[i]
			var created struct {
				ID         string `json:"id"`
				Version    int64  `json:"version"`
				RevisionID string `json:"revision_id"`
			}
			body := map[string]any{"env": f.env, "slug": j.Slug, "catalog_id": "load-echo", "catalog_version": "1", "policy_id": "load-policy",
				"policy_version": "1", "mode": "central", "target_ids": j.Targets, "schedule": j.Schedule, "timezone": "UTC", "reason": "load: create job"}
			res, e := f.admin.okRetry(ctx, "POST", "/cronhub/jobs"+f.scopeQuery(), body, nil)
			if e == nil {
				e = res.decode(&created)
			}
			version := created.Version
			for _, step := range []string{"approve", "publish"} {
				if e != nil {
					break
				}
				var m struct {
					Version int64 `json:"version"`
				}
				path := fmt.Sprintf("/cronhub/jobs/%s/revisions/%s/%s%s", created.ID, created.RevisionID, step, f.scopeQuery())
				res, e = f.reviewer.okRetry(ctx, "POST", path, map[string]string{"reason": "load: " + step}, map[string]string{"If-Match": fmt.Sprintf("\"v%d\"", version)})
				if e == nil {
					if e = res.decode(&m); e == nil && m.Version > 0 {
						version = m.Version
					}
				}
			}
			if e != nil {
				errs <- fmt.Errorf("job %s: %w", j.Slug, e)
				return
			}
			j.ID, j.Version = created.ID, version
			out[i] = j
		}(i)
	}
	wg.Wait()
	close(errs)
	if e := <-errs; e != nil {
		return e
	}
	f.jobs = out
	return nil
}

// resumeJobs lifts the pause again (the rollback drill pauses the schedule while it swaps the build).
func (f *fixture) resumeJobs(ctx context.Context) error {
	if err := f.admin.elevate(ctx); err != nil {
		return err
	}
	for _, j := range f.jobs {
		res, e := f.admin.okRetry(ctx, http.MethodGet, "/cronhub/jobs/"+j.ID+f.scopeQuery(), nil, nil)
		var cur struct {
			Version int64 `json:"version"`
		}
		if e == nil {
			e = res.decode(&cur)
		}
		if e == nil {
			_, e = f.admin.okRetry(ctx, "POST", "/cronhub/jobs/"+j.ID+"/resume"+f.scopeQuery(), map[string]string{"reason": "load: resume"}, map[string]string{"If-Match": fmt.Sprintf("\"v%d\"", cur.Version)})
		}
		if e != nil {
			return fmt.Errorf("resume %s: %w", j.Slug, e)
		}
	}
	return nil
}

// pauseJobs stops new ticks (a pause is a request at the center; Central jobs stop at once).
func (f *fixture) pauseJobs(ctx context.Context) error {
	if err := f.admin.elevate(ctx); err != nil {
		return err
	}
	sem := make(chan struct{}, f.par)
	errs := make(chan error, len(f.jobs))
	var wg sync.WaitGroup
	for _, j := range f.jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j jobInfo) {
			defer wg.Done()
			defer func() { <-sem }()
			res, e := f.admin.okRetry(ctx, http.MethodGet, "/cronhub/jobs/"+j.ID+f.scopeQuery(), nil, nil)
			var cur struct {
				Version int64 `json:"version"`
			}
			if e == nil {
				e = res.decode(&cur)
			}
			if e == nil {
				_, e = f.admin.okRetry(ctx, "POST", "/cronhub/jobs/"+j.ID+"/pause"+f.scopeQuery(), map[string]string{"reason": "load: end of run"}, map[string]string{"If-Match": fmt.Sprintf("\"v%d\"", cur.Version)})
			}
			if e != nil {
				errs <- fmt.Errorf("pause %s: %w", j.Slug, e)
			}
		}(j)
	}
	wg.Wait()
	close(errs)
	return <-errs
}
