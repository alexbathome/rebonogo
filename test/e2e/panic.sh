#!/bin/bash
# Version 5 panics while booting. Nothing on the node can react to that, so the
# kernel resets the machine and sd-boot starts the last good version.
VM=panic
. "$(dirname "$0")/lib.sh"
start_vm 1
wait_status 1 good
serve
publish os 5
stage
wait_status 5 staged
apply
wait_boot 1 90
wait_status 5 'unproven or failed'
assert_eq "panics" "$(grep -ac 'Kernel panic - not syncing' "$dir/serial.log")" 1
assert_eq "kexecs" "$(kexecs)" 1
assert_eq "firmware boots" "$(firmware_boots)" 2
log PASS
