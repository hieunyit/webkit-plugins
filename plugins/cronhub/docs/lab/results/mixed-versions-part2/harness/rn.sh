#!/usr/bin/env bash
# rn.sh <cmd> <name> ... : lab runner containers (no systemd, foreground runner, in_process catalog)
set -euo pipefail
S=${S:?}
NET=cronhub-mix2_default
cmd=$1; name=$2; c=cronhub-mix2-rn-$name; shift 2
case $cmd in
 create) # <ver cur|p2|v0>
  ver=$1
  docker run -d --init --name $c --network $NET --cpus 0.3 --memory 256m --cap-drop ALL --cap-add SETUID --cap-add SETGID --cap-add KILL \
    --security-opt no-new-privileges:true -v $S/bin/runner-$ver:/stage/webkit-runner:ro -v $S/certs/server-ca.crt:/stage/ca.pem:ro \
    -v $S/mixtask:/stage/mixtask:ro debian:12 sleep infinity >/dev/null
  # root-owned, protected copies as the README requires (a bind mount would be owned by the host uid)
  docker exec $c sh -c 'install -d -m 0700 /var/lib/webkit-runner; install -d -m 0755 /etc/webkit-runner /usr/local/libexec/cronhub; install -o root -g root -m 0755 /stage/webkit-runner /usr/local/bin/webkit-runner; install -o root -g root -m 0644 /stage/ca.pem /etc/webkit-runner/ca.pem; install -o root -g root -m 0755 /stage/mixtask /usr/local/libexec/cronhub/mixtask; touch /var/log/runner.log'
  ;;
 config) # <runner-id> <scope> <server-host> <ver>
  rid=$1; scope=$2; host=$3; ver=$4; slots=${5:-1}
  exec_blk='"execution": {"catalog_exec": "in_process", "central_slots": '$slots'},'
  [ "$ver" = v0 ] && exec_blk=''
  docker exec -i $c sh -c 'cat > /etc/webkit-runner/runner.json' <<JSON
{
  "server": "https://$host:8080",
  "runner_id": "$rid",
  "scope_id": "$scope",
  "environment": "dev",
  "ca_file": "/etc/webkit-runner/ca.pem",
  "state_dir": "/var/lib/webkit-runner",
  "poll_seconds": 1,
  "log_limit_bytes": 16384,
  $exec_blk
  "tasks": [{
    "id": "mix.task", "version": "1.0.0", "policy_id": "mix-policy", "policy_version": "1.0.0",
    "executable": "/usr/local/libexec/cronhub/mixtask", "working_directory": "/", "uid": 65534, "gid": 65534,
    "timeout_seconds": 240, "capture_output": true
  }]
}
JSON
  ;;
 enroll) # <token>
  printf %s "$1" | docker exec -i $c sh -c 'umask 077; cat > /run/enroll.tok'
  docker exec $c /usr/local/bin/webkit-runner enroll --config /etc/webkit-runner/runner.json --token-file /run/enroll.tok
  docker exec $c rm -f /run/enroll.tok
  ;;
 start)
  docker exec -d $c sh -c 'echo $$ > /run/runner.pid; exec /usr/local/bin/webkit-runner run --config /etc/webkit-runner/runner.json >> /var/log/runner.log 2>&1'
  ;;
 stop) # graceful SIGTERM
  docker exec $c sh -c 'kill -TERM $(cat /run/runner.pid) 2>/dev/null; true' ;;
 kill9)
  docker exec $c sh -c 'kill -9 $(cat /run/runner.pid) 2>/dev/null; true' ;;
 log) docker exec $c cat /var/log/runner.log ;;
 execs) docker exec $c sh -c 'cat /tmp/mix-exec.log 2>/dev/null | wc -l' ;;
 hang-on) docker exec $c touch /tmp/mix-hang ;;
 hang-off) docker exec $c rm -f /tmp/mix-hang ;;
 server) # <new-host> : change the server in the config (LB re-route)
  docker exec $c sed -i "s#\"server\": \"https://[^\"]*\"#\"server\": \"https://$1:8080\"#" /etc/webkit-runner/runner.json ;;
 rm) docker rm -f $c >/dev/null ;;
esac
