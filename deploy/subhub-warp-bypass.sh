#!/bin/sh
# Keep SubHub (uid 999) and nginx (uid 33) off the WireGuard/warp default route.
#
# wg-quick@warp auto-assigns its rules around priority 32742-32749, so these
# rules must use a much lower priority (1000) to be evaluated first.
set -eu

UIDS="999 33"
PRIO=1000
LEGACY_PRIO=32750

remove_rules() {
	for uid in $UIDS; do
		ip rule del uidrange "$uid-$uid" lookup main priority "$PRIO" 2>/dev/null || true
		ip -6 rule del uidrange "$uid-$uid" unreachable priority "$PRIO" 2>/dev/null || true
		# Older installs used 32750; clean them up when upgrading in place.
		ip rule del uidrange "$uid-$uid" lookup main priority "$LEGACY_PRIO" 2>/dev/null || true
		ip -6 rule del uidrange "$uid-$uid" unreachable priority "$LEGACY_PRIO" 2>/dev/null || true
	done
}

add_rules() {
	for uid in $UIDS; do
		ip rule add uidrange "$uid-$uid" lookup main priority "$PRIO"
		ip -6 rule add uidrange "$uid-$uid" unreachable priority "$PRIO"
	done
}

check_rules() {
	for uid in $UIDS; do
		ip rule show | grep -q "uidrange $uid-$uid lookup main" || return 1
		ip -6 rule show | grep -q "uidrange $uid-$uid unreachable" || return 1
	done
	# A rule can exist yet still lose to an earlier wg-quick rule; verify the
	# effective route rather than just the presence of our rules.
	route=$(ip route get 1.1.1.1 uid 999 2>/dev/null) || return 1
	case "$route" in
		*" dev warp "*) return 1 ;;
	esac
	return 0
}

case "${1:-}" in
	--remove) remove_rules ;;
	--check) check_rules ;;
	-*|--*) echo "usage: $0 [--remove|--check]" >&2; exit 2 ;;
	*) remove_rules; add_rules; check_rules ;;
esac
