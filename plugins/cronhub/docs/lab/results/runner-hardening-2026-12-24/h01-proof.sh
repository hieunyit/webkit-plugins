# ---------------------------------------------------------------- H01 (scratch, hardening branch): bus view of task units
if want H01; then
  chk='if test -e /run/dbus/system_bus_socket; then echo BUS-VISIBLE; else echo BUS-HIDDEN; fi; if test -d /run/systemd/journal; then echo JOURNAL-OK; fi; systemctl is-system-running 2>&1 | head -1; logger -t h01 hello && echo LOGGER-OK; getent passwd root >/dev/null && echo GETENT-OK'
  a=$(claim_script labacct bash "$chk"); r=$($CTLPY wait-result "$a" 60)
  a2=$(claim_script root bash "$chk"); r2=$($CTLPY wait-result "$a2" 60)
  [ "$(jget "$r" "d['status']")" = succeeded ] && [[ $r == *BUS-HIDDEN* ]] && [[ $r == *JOURNAL-OK* ]] && [[ $r == *LOGGER-OK* ]] && [[ $r == *GETENT-OK* ]] \
    && [ "$(jget "$r2" "d['status']")" = succeeded ] && [[ $r2 == *BUS-VISIBLE* ]]
  record H01 $? "non-root=$r ; root=$r2"
fi
