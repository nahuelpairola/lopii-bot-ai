#!/usr/bin/env bash
#
# Proves the Lean model of the movement guard:  bash formal/check.sh
#
# Builds every proof, then audits the axioms the theorems in Audit.lean rest
# on. A `sorry`, a `native_decide` or a hand-declared `axiom` all compile; only
# the axiom list gives them away. Anything beyond Lean's three standard axioms
# (propext, Classical.choice, Quot.sound) fails.

set -euo pipefail
cd "$(dirname "$0")"

lake build 2>&1 | { grep -v 'could not canonicalize path' || true; }

out=$(lake env lean Audit.lean 2>&1 | grep -v 'could not canonicalize path')
echo "$out"

axioms=$(echo "$out" | sed "s/^'[^']*' depends on axioms://" | tr -d '[],' | tr -s ' \n' '\n' | grep -v '^$' || true)
extra=$(echo "$axioms" | grep -vxE 'propext|Classical\.choice|Quot\.sound' || true)
if [ -n "$extra" ]; then
	echo "formal: non-standard axioms: $extra"
	exit 1
fi
echo "formal: OK"
