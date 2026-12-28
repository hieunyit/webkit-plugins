package main

// LAB ONLY. realcenter: operator-side driver of a real Webkit + CronHub for the labs (backend.sh starts one). It is the
// "mixlab" driver of the mixed-versions lab (docs/lab/mixed-versions-2026-12-29.md) plus managed scripts. Each invocation is one step; the session (cookies, CSRF,
// recovery codes) and the fixture ids live in a state file so shell scripts can interleave docker actions.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

const password = "Mixed-Passw0rd-12345"

type state struct {
	Admin    sess              `json:"admin"`
	Reviewer sess              `json:"reviewer"`
	Scope    string            `json:"scope"`
	Role     string            `json:"role"`
	Env      string            `json:"env"`
	Runners  map[string]rinfo  `json:"runners"`
	Jobs     map[string]string `json:"jobs"`
	Scripts  map[string]string `json:"scripts"` // slug -> script_version_id
}
type rinfo struct {
	ID, Token, SA string
}
type sess struct {
	Cookies  map[string]string `json:"cookies"`
	CSRF     string            `json:"csrf"`
	Recovery []string          `json:"recovery"`
	UserID   string            `json:"user_id"`
	Email    string            `json:"email"`
}

var (
	statePath = os.Getenv("MIX_STATE")
	caFile    = os.Getenv("MIX_CA")
	st        state
)

func load() {
	b, err := os.ReadFile(statePath)
	if err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Runners == nil {
		st.Runners = map[string]rinfo{}
	}
	if st.Jobs == nil {
		st.Jobs = map[string]string{}
	}
}
func init() { st.Scripts = map[string]string{} }
func save() {
	b, _ := json.MarshalIndent(st, "", " ")
	if err := os.WriteFile(statePath, b, 0o600); err != nil {
		die(err)
	}
}
func die(err error) { fmt.Fprintln(os.Stderr, "ERROR:", err); os.Exit(1) }

func open(base string, s *sess) *adminSession {
	a, err := newAdminSession(base, caFile)
	if err != nil {
		die(err)
	}
	u, _ := url.Parse(base)
	var cs []*http.Cookie
	for k, v := range s.Cookies {
		cs = append(cs, &http.Cookie{Name: k, Value: v, Path: "/"})
	}
	a.http.Jar.SetCookies(&url.URL{Scheme: "https", Host: u.Hostname()}, cs)
	a.csrf, a.recovery, a.userID, a.email = s.CSRF, s.Recovery, s.UserID, s.Email
	return a
}
func persist(a *adminSession, base string, s *sess) {
	u, _ := url.Parse(base)
	s.Cookies = map[string]string{}
	for _, c := range a.http.Jar.Cookies(&url.URL{Scheme: "https", Host: u.Hostname()}) {
		s.Cookies[c.Name] = c.Value
	}
	s.CSRF, s.Recovery, s.UserID, s.Email = a.csrf, a.recovery, a.userID, a.email
}

func ensureElevated(ctx context.Context, a *adminSession) {
	res, err := a.ok(ctx, "GET", "/auth/sessions/current", nil, nil)
	if err != nil {
		die(err)
	}
	var cur struct {
		Elevated string `json:"elevated_until"`
	}
	_ = res.decode(&cur)
	if t, e := time.Parse(time.RFC3339, cur.Elevated); e == nil && time.Until(t) > 4*time.Minute {
		return
	}
	if err := a.elevate(ctx); err != nil {
		die(err)
	}
}

func main() {
	base := flag.String("base", "", "replica base URL, https://localhost:PORT")
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 || *base == "" {
		die(fmt.Errorf("usage: mixlab -base URL <cmd> ..."))
	}
	load()
	ctx := context.Background()
	cmd, rest := args[0], args[1:]
	admin := open(*base, &st.Admin)
	rev := open(*base, &st.Reviewer)
	q := "?scope_id=" + st.Scope
	out := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	jobVersion := func(id string) int64 {
		res, err := admin.ok(ctx, "GET", "/cronhub/jobs/"+id+q, nil, nil)
		if err != nil {
			die(err)
		}
		var j struct {
			Version int64 `json:"version"`
		}
		_ = res.decode(&j)
		return j.Version
	}
	switch cmd {
	case "init": // invite-admin invite-reviewer
		if err := admin.accept(ctx, rest[0], password, "Mixed admin"); err != nil {
			die(err)
		}
		if err := rev.accept(ctx, rest[1], password, "Mixed reviewer"); err != nil {
			die(err)
		}
		ensureElevated(ctx, admin)
		ensureElevated(ctx, rev)
		var g struct {
			ID string `json:"id"`
		}
		res, err := admin.okRetry(ctx, "POST", "/groups", map[string]string{"name": "Mixed CronHub group"}, nil)
		if err == nil {
			err = res.decode(&g)
		}
		if err != nil {
			die(err)
		}
		st.Scope, st.Env = g.ID, "dev"
		var role struct {
			ID string `json:"id"`
		}
		res, err = admin.okRetry(ctx, "POST", "/roles", map[string]any{"name": "Mixed CronHub runner identity", "permissions": []string{"cronhub:runner"}}, nil)
		if err == nil {
			err = res.decode(&role)
		}
		if err != nil {
			die(err)
		}
		st.Role = role.ID
		fmt.Println("scope", st.Scope)
	case "mkrunner": // name
		ensureElevated(ctx, admin)
		name := rest[0]
		scope := map[string]string{"module": "cronhub", "type": "cronhub_group", "id": st.Scope}
		var sa struct {
			ID string `json:"id"`
		}
		res, err := admin.okRetry(ctx, "POST", "/service-accounts", map[string]string{"name": name, "owner_user_id": admin.userID}, nil)
		if err == nil {
			err = res.decode(&sa)
		}
		if err == nil {
			_, err = admin.okRetry(ctx, "POST", "/role-bindings", map[string]any{"subject_type": "service_account", "subject_id": sa.ID, "role_id": st.Role, "scope": scope}, nil)
		}
		var c struct {
			ID    string `json:"id"`
			Token string `json:"enrollment_token"`
		}
		if err == nil {
			res, err = admin.okRetry(ctx, "POST", "/cronhub/runners"+q, map[string]string{"env": st.Env, "name": name, "service_account_id": sa.ID, "reason": "mixed lab: bind " + name}, nil)
		}
		if err == nil {
			err = res.decode(&c)
		}
		if err != nil {
			die(err)
		}
		st.Runners[name] = rinfo{ID: c.ID, Token: c.Token, SA: sa.ID}
		fmt.Println(c.ID)
	case "catalog": // id ver policy pver
		ensureElevated(ctx, admin)
		res, err := admin.okRetry(ctx, "GET", "/cronhub/settings"+q, nil, nil)
		if err != nil {
			die(err)
		}
		var s struct {
			Version int64 `json:"version"`
		}
		_ = res.decode(&s)
		_, err = admin.okRetry(ctx, "PATCH", "/cronhub/settings"+q, map[string]any{"catalog_id": rest[0], "catalog_version": rest[1], "policy_id": rest[2], "policy_version": rest[3], "reason": "mixed lab: approved task"},
			map[string]string{"Content-Type": "application/merge-patch+json", "If-Match": fmt.Sprintf("\"v%d\"", s.Version), "Idempotency-Key": uuid.NewString()})
		if err != nil {
			die(err)
		}
		fmt.Println("catalog", rest[0])
	case "mkjob": // slug task ver policy pver runner...
		ensureElevated(ctx, admin)
		ensureElevated(ctx, rev)
		var ids []string
		for _, n := range rest[5:] {
			ids = append(ids, st.Runners[n].ID)
		}
		body := map[string]any{"env": st.Env, "slug": rest[0], "catalog_id": rest[1], "catalog_version": rest[2], "policy_id": rest[3], "policy_version": rest[4],
			"mode": "manual", "target_ids": ids, "reason": "mixed lab: create job"}
		makeJob(ctx, admin, rev, q, rest[0], body)
	case "mkscript": // slug file
		ensureElevated(ctx, admin)
		src, err := os.ReadFile(rest[1])
		if err != nil {
			die(err)
		}
		var c struct {
			Version string `json:"script_version_id"`
		}
		res, err := admin.okRetry(ctx, "POST", "/cronhub/scripts"+q, map[string]any{"slug": rest[0], "name": rest[0], "interpreter": "bash", "content": string(src), "reason": "lab: script"}, nil)
		if err == nil {
			err = res.decode(&c)
		}
		if err != nil {
			die(err)
		}
		st.Scripts[rest[0]] = c.Version
		fmt.Println(c.Version)
	case "mkscriptjob": // slug script-slug run_as policy pver runner...
		ensureElevated(ctx, admin)
		ensureElevated(ctx, rev)
		var ids []string
		for _, n := range rest[5:] {
			ids = append(ids, st.Runners[n].ID)
		}
		makeJob(ctx, admin, rev, q, rest[0], map[string]any{"env": st.Env, "slug": rest[0], "task_kind": "script", "script_version_id": st.Scripts[rest[1]], "run_as": rest[2],
			"policy_id": rest[3], "policy_version": rest[4], "mode": "manual", "target_ids": ids, "reason": "lab: create script job"})
	case "run": // slug
		ensureElevated(ctx, admin)
		id := st.Jobs[rest[0]]
		res, err := admin.okRetry(ctx, "POST", "/cronhub/jobs/"+id+"/runs"+q, map[string]string{"reason": "mixed lab: manual run"}, map[string]string{"If-Match": fmt.Sprintf("\"v%d\"", jobVersion(id))})
		if err != nil {
			die(err)
		}
		fmt.Println(string(res.Body))
	case "cancel": // attempt id, attempt version
		ensureElevated(ctx, admin)
		res, err := admin.okRetry(ctx, "POST", "/cronhub/attempts/"+rest[0]+"/cancel"+q, map[string]string{"reason": "mixed lab: cancel"}, map[string]string{"If-Match": "\"v" + rest[1] + "\""})
		if err != nil {
			die(err)
		}
		fmt.Println(string(res.Body))
	case "reconcile": // attempt id, version, outcome
		ensureElevated(ctx, admin)
		res, err := admin.okRetry(ctx, "POST", "/cronhub/attempts/"+rest[0]+"/reconcile"+q, map[string]string{"outcome": rest[2], "reason": "mixed lab: operator reconcile"}, map[string]string{"If-Match": "\"v" + rest[1] + "\""})
		if err != nil {
			die(err)
		}
		fmt.Println(string(res.Body))
	case "get": // path (with ? params appended automatically)
		res, err := admin.do(ctx, "GET", rest[0]+map[bool]string{true: "&", false: "?"}[strings.Contains(rest[0], "?")]+"scope_id="+st.Scope, nil, nil)
		if err != nil {
			die(err)
		}
		fmt.Printf("%d %s\n", res.Status, res.Body)
	case "token": // runner name -> enrollment token
		fmt.Println(st.Runners[rest[0]].Token)
	case "runner-id":
		fmt.Println(st.Runners[rest[0]].ID)
	case "job-id":
		fmt.Println(st.Jobs[rest[0]])
	case "scope":
		fmt.Println(st.Scope)
	default:
		die(fmt.Errorf("unknown %s", cmd))
	}
	persist(admin, *base, &st.Admin)
	persist(rev, *base, &st.Reviewer)
	save()
	_ = out
}

// makeJob creates a job, approves and publishes its revision as the second person, and prints the job id.
func makeJob(ctx context.Context, admin, rev *adminSession, q, slug string, body map[string]any) {
	var c struct {
		ID         string `json:"id"`
		Version    int64  `json:"version"`
		RevisionID string `json:"revision_id"`
	}
	res, err := admin.okRetry(ctx, "POST", "/cronhub/jobs"+q, body, nil)
	if err == nil {
		err = res.decode(&c)
	}
	v := c.Version
	for _, step := range []string{"approve", "publish"} {
		if err != nil {
			break
		}
		var m struct {
			Version int64 `json:"version"`
		}
		res, err = rev.okRetry(ctx, "POST", fmt.Sprintf("/cronhub/jobs/%s/revisions/%s/%s%s", c.ID, c.RevisionID, step, q), map[string]string{"reason": "mixed lab: " + step}, map[string]string{"If-Match": fmt.Sprintf("\"v%d\"", v)})
		if err == nil && res.decode(&m) == nil && m.Version > 0 {
			v = m.Version
		}
	}
	if err != nil {
		die(err)
	}
	st.Jobs[slug] = c.ID
	fmt.Println(c.ID)
}
