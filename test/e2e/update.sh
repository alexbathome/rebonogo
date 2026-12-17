#!/bin/bash
# 1 -> 2 -> 3 by kexec, without a firmware reset. The second update reuses the
# slot the first version ran from.
VM=update
. "$(dirname "$0")/lib.sh"
start_vm 1 -no-reboot
wait_status 1 good
serve
node 'echo survives >/var/lib/marker'

publish os 2
mv "$dir/www/os/SHA256SUMS.asc" "$dir/signature"
if node rebonogo stage >"$dir/unsigned.log" 2>&1; then fail "an unsigned update was accepted"; fi
grep -qi 'SHA256SUMS.asc' "$dir/unsigned.log" || fail "refused for another reason: $(tail -n 3 "$dir/unsigned.log")"
mv "$dir/signature" "$dir/www/os/SHA256SUMS.asc"
stage
wait_status 2 staged
assert_eq "kured sentinel" "$(node cat /run/rebonogo/kexec-required)" 2
apply
wait_boot 2
wait_status 2 good

publish os 3
stage
wait_status 3 staged
assert_eq "entries kept" "$(node rebonogo status | grep -Ec '^[* ] [0-9]')" 2
apply
wait_boot 3
wait_status 3 good

assert_eq "/var contents" "$(node cat /var/lib/marker)" survives
assert_eq "slots" "$(node 'lsblk -nro PARTLABEL /dev/vda | grep -E "^rebonogo_[0-9]+$" | sort | paste -sd,')" rebonogo_2,rebonogo_3
assert_eq "firmware boots" "$(firmware_boots)" 1
assert_eq "kexecs" "$(kexecs)" 2
log PASS
