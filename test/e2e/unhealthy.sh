#!/bin/bash
# Version 4 boots, but a service fails. The agent returns to 1 by kexec, and
# does not offer 4 again.
VM=unhealthy
. "$(dirname "$0")/lib.sh"
start_vm 1 -no-reboot
wait_status 1 good
serve
publish os 4
stage
wait_status 4 staged
apply
wait_boot 1
wait_status 4 'unproven or failed'
grep -aq 'version 4 is unhealthy' <(node 'journalctl -b -1 -u rebonogo-health -o cat --no-pager') || fail "no rollback message"
node 'journalctl -b -1 -u rebonogo-health -o cat --no-pager' | grep -q test-broken.service || fail "the failed unit is not named"
if node rebonogo apply; then fail "a failed version was applied again"; fi
assert_eq "firmware boots" "$(firmware_boots)" 1
assert_eq "kexecs" "$(kexecs)" 2
log PASS
