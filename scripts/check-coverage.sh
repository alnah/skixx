#!/bin/sh
set -eu

profile=${1:-coverage.out}
minimum=${2:-90}

[ -r "$profile" ] || {
	printf 'coverage: missing profile %s\n' "$profile" >&2
	exit 1
}

awk -v min="$minimum" '
	/^mode:/ { next }
	NF == 0 { next }
	NF < 3 { bad = 1; next }
	{
		total += $2
		if ($3 > 0) covered += $2
	}
	END {
		if (bad) {
			print "coverage: malformed profile" > "/dev/stderr"
			exit 1
		}
		if (total <= 0) {
			print "coverage: no statements" > "/dev/stderr"
			exit 1
		}
		if (covered * 100 <= total * min) {
			printf "coverage: %.2f%% (%d/%d) <= %s%%\n",
				covered * 100 / total, covered, total, min > "/dev/stderr"
			exit 1
		}
		printf "coverage: %.2f%% (%d/%d) > %s%%\n",
			covered * 100 / total, covered, total, min
	}
' "$profile"
