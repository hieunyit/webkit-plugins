export PATH=$PATH:/usr/local/go/bin
export S=${S:?set S to the scratch directory that holds h/ bin/ certs/ evidence/}
export PROJ=cronhub-mix2 NET=cronhub-mix2_default
export MIX_PORT_OLD=${MIX_PORT_OLD:?random free local port for the p2 replica} MIX_PORT_NEW=${MIX_PORT_NEW:?random free local port for the current replica}; export MIX_CERTS=$S/certs MIX_STATE=$S/state.json MIX_CA=$S/certs/server-ca.crt MIX_OPLOG=$S/evidence/operator-requests.log
dc() { docker compose -p $PROJ -f $S/h/compose.yml "$@"; }
pq() { docker exec -i ${PROJ}-db-1 psql -U webkit -d webkit_test -At -F'|' -c "$1"; }
pqf() { docker exec -i ${PROJ}-db-1 psql -U webkit -d webkit_test -At -F'|' "$@"; }
mx() { local b=$1; shift; $S/bin/mixlab -base $b "$@"; }
ports() { OLDP=$(docker port ${PROJ}-webkit-old-1 8080/tcp 2>/dev/null | head -1 | sed 's/.*://'); NEWP=$(docker port ${PROJ}-webkit-new-1 8080/tcp 2>/dev/null | head -1 | sed 's/.*://'); DBP=$(docker port ${PROJ}-db-1 5432/tcp | head -1 | sed 's/.*://'); OLD=https://localhost:$OLDP; NEW=https://localhost:$NEWP; export OLDP NEWP DBP OLD NEW; }
