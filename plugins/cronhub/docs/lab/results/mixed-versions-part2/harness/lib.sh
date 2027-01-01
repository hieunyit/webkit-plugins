. "$(dirname "${BASH_SOURCE[0]}")/env.sh"
export MIX_OPLOG=$S/evidence/operator-requests.log
hascol() { pq "select count(*) from information_schema.columns where table_schema='cronhub' and table_name='execution_attempts' and column_name='runner_id'"; }
# attempts of a job: execution, runner name, attempt id, version, status, runner_id column (n/a before 00032), result rows
attempts() { # <slug>
  local rc="coalesce(a.runner_id::text,'NULL')"; [ "$(hascol)" = 0 ] && rc="'n/a'"
  pq "select left(e.id::text,8) exec, t.runner_name, a.id, a.version, a.status, $rc, a.attempt_no, (select count(*) from cronhub.attempt_results r where r.attempt_id=a.id) results, (select count(*) from cronhub.execution_events v where v.attempt_id=a.id) events
      from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id
      join cronhub.jobs j on j.id=e.job_id where j.slug='$1' order by e.created_at, t.runner_name, a.attempt_no"
}
waitfinal() { # <slug> <expected attempts> [limit s]  -- bounded wait on a condition: every attempt of the job finished
  local n=0 lim=${3:-90}
  while [ $n -lt $lim ]; do
    local open total
    total=$(pq "select count(*) from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$1'")
    open=$(pq "select count(*) from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$1' and a.finished_at is null")
    if [ "$total" = "$2" ] && [ "$open" = 0 ]; then echo "settled after ${n}s"; return 0; fi
    sleep 1; n=$((n+1))
  done
  echo "NOT SETTLED after ${lim}s"; return 1
}
cnt() { pq "select count(*) from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$1' and a.status='$2'"; }
waitstatus() { # <slug> <status> <n> [limit]
  local i=0 lim=${4:-60}
  while [ $i -lt $lim ]; do [ "$(cnt $1 $2)" = "$3" ] && { echo "$3 attempt(s) $2 after ${i}s"; return 0; }; sleep 1; i=$((i+1)); done
  echo "TIMEOUT waiting $3 x $2 (have $(cnt $1 $2))"; return 1
}
cancelall() { # <base> <slug> : cancel every running attempt of the job
  pq "select a.id, a.version from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$2' and a.finished_at is null" | while IFS='|' read -r id ver; do mx $1 cancel $id $ver | cut -c1-200; done
}
procs() { docker exec cronhub-mix2-rn-$1 sh -c 'ls /proc | grep -E "^[0-9]+$" | while read p; do tr "\0" " " < /proc/$p/cmdline 2>/dev/null; echo; done 2>/dev/null | grep -E "mixtask" | grep -v grep | wc -l'; }
fivexx() { for c in "$@"; do echo "$c: $(docker logs $c 2>&1 | grep -c '"msg":"http request".*"status":5[0-9][0-9]')"; done; }
renewcred() { # <runner name> <base> : make the credential due on both sides (server row and runner file), restart, wait for the new generation
  local n=$1 rid g0 g1
  rid=$(mx $2 runner-id $n); g0=$(pq "select generation from core.machine_credentials where runner_id='$rid'")
  ./rn.sh stop $n; local i=0; while [ $i -lt 30 ]; do docker exec cronhub-mix2-rn-$n sh -c 'kill -0 $(cat /run/runner.pid) 2>/dev/null' || break; sleep 1; i=$((i+1)); done
  pq "update core.machine_credentials set expires_at=now()+interval '9 hours' where runner_id='$rid'" >/dev/null
  docker exec cronhub-mix2-rn-$n sh -c "sed -i 's/\"expires_at\":\"[^\"]*\"/\"expires_at\":\"'\$(date -u -d '+9 hours' +%Y-%m-%dT%H:%M:%SZ)'\"/' /var/lib/webkit-runner/credentials.json"
  ./rn.sh start $n
  i=0; while [ $i -lt 60 ]; do g1=$(pq "select generation from core.machine_credentials where runner_id='$rid'"); [ "$g1" != "$g0" ] && break; sleep 1; i=$((i+1)); done
  echo "renewal $n: generation $g0 -> $g1 after ${i}s; file expires_at now: $(docker exec cronhub-mix2-rn-$n grep -o '"expires_at":"[^"]*"' /var/lib/webkit-runner/credentials.json); server expires_at: $(pq "select expires_at from core.machine_credentials where runner_id='$rid'")"
  ./rn.sh log $n | grep -i "renew" | tail -3 | cut -c1-200
}
routes() { for a in "$@"; do for r in old new; do echo "  attempt ${a:0:8} replica-$r: $(docker logs cronhub-mix2-webkit-$r-1 2>&1 | grep "\"path\":\"[^\"]*$a" | sed 's/.*"path":"\([^"]*\)".*"status":\([0-9]*\).*/\1 \2/' | sed "s#/api/v1/cronhub/runners/[0-9a-f-]*/attempts/$a/##" | tr '\n' ',')"; done; done; }
integrity() { # per runner: attempts that reached a start in the database vs real task starts in the container; duplicates; open work
  echo "-- integrity: $1"
  for n in "$@"; do :; done
  pq "select t.runner_name, count(*) filter (where a.started_at is not null) started, count(*) attempts, count(*) filter (where a.attempt_no>1) retries, count(*) filter (where a.finished_at is null) open from cronhub.execution_attempts a join cronhub.execution_targets t on t.id=a.target_id group by 1 order by 1" | while IFS='|' read -r name st at rt op; do
    short=$(echo $name); printf '   %s: db started=%s attempts=%s attempt_no>1=%s open=%s | container task starts=%s\n' $name $st $at $rt $op "$(./rn.sh execs $short 2>/dev/null)"; done
  echo "   results rows per attempt >1: $(pq 'select count(*) from (select attempt_id from cronhub.attempt_results group by 1 having count(*)>1) x'); attempts with duplicate event versions: $(pq 'select count(*) from (select attempt_id,version from cronhub.execution_events group by 1,2 having count(*)>1) x'); executions: $(pq 'select count(*) from cronhub.job_executions'); targets without attempt: $(pq 'select count(*) from cronhub.execution_targets t where not exists (select 1 from cronhub.execution_attempts a where a.target_id=t.id)')"
}
leaseloss() { # <label> <base ops run> <slug> <runners...>
  local label=$1 base=$2 slug=$3; shift 3
  echo "## $label lease loss: runners cut from the network (lease is 120 s)"
  for n in "$@"; do ./rn.sh hang-on $n; done
  mx $base mkjob $slug mix.task 1.0.0 mix-policy 1.0.0 "$@" >/dev/null 2>&1 || true; mx $base run $slug >/dev/null
  waitstatus $slug running $# 60
  for n in "$@"; do docker network disconnect cronhub-mix2_default cronhub-mix2-rn-$n; done
  local i=0; while [ $i -lt 300 ]; do [ "$(cnt $slug running)" = 0 ] && break; sleep 1; i=$((i+1)); done
  echo "server side: no attempt running after ${i}s cut; statuses:"; attempts $slug
  for n in "$@"; do echo "task processes in $n while cut: $(procs $n)"; done
  for n in "$@"; do docker network connect cronhub-mix2_default cronhub-mix2-rn-$n; done
  waitstatus $slug unknown $# 60
  attempts $slug
  for n in "$@"; do echo "task processes in $n after reconnect: $(procs $n)"; ./rn.sh hang-off $n; done
  pq "select a.id,a.version from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$slug' and a.status='unknown'" | while IFS='|' read -r id v; do echo "operator reconcile via replica ${base}: $(mx $base reconcile $id $v failed | tr -d '\n' | cut -c1-120)"; done
  attempts $slug
}
lbto() { docker exec ${PROJ}-lb sh -c "echo $1:8080 > /run/target"; echo "$(date -u +%H:%M:%S.%N | cut -c1-12) lb -> $1"; }
addrunner() { # <name> <cur|p2> [slots] : create, register (via $NEW or $OLD whichever serves), enroll through the LB, start
  local n=$1 v=$2 sl=${3:-1} base=${ADDBASE:-$OLD} sc rid
  sc=$(mx $base scope); ./rn.sh create $n $v; rid=$(mx $base mkrunner $n); ./rn.sh config $n $rid $sc webkit $v $sl
  ./rn.sh enroll $n "$(mx $base token $n)" 2>&1 | tail -1; ./rn.sh start $n
}
aids() { pq "select a.id from cronhub.job_executions e join cronhub.execution_targets t on t.execution_id=e.id join cronhub.execution_attempts a on a.target_id=t.id join cronhub.jobs j on j.id=e.job_id where j.slug='$1' order by e.created_at, t.runner_name"; }
# count of requests of an attempt on a replica: <old|new> <attempt id> <route suffix> <status>
nreq() { docker logs ${PROJ}-webkit-$1-1 2>&1 | grep "\"path\":\"[^\"]*$2/$3\"" | grep -c "\"status\":$4"; }
execs() { for n in "$@"; do echo -n "$n=$(./rn.sh execs $n) "; done; echo; }
tl() { python3 -I $S/h/timeline.py "$@"; }
# waitreq <old|new> <attempt ids...> -- <route> <status> <limit s>: bounded wait until every attempt has >=1 such request on that replica since $MARK (UTC iso)
waitreq() { local rep=$1; shift; local ids=(); while [ "$1" != "--" ]; do ids+=("$1"); shift; done; shift; local route=$1 st=$2 lim=$3 i=0 ok
  while [ $i -lt $lim ]; do ok=1
    for a in "${ids[@]}"; do c=$(docker logs --since "$MARK" ${PROJ}-webkit-$rep-1 2>&1 | grep "\"path\":\"[^\"]*$a/$route\"" | grep -c "\"status\":$st"); [ "$c" -ge 1 ] || ok=0; done
    [ $ok = 1 ] && { echo "   every attempt had $route $st on replica-$rep after ${i}s"; return 0; }; sleep 1; i=$((i+1)); done
  echo "   TIMEOUT after ${lim}s waiting for $route $st on replica-$rep"; return 1; }
