#!/usr/bin/env bash
set -euo pipefail
# Usage: bash run-review.sh /path/to/immutable-source-preview
# Both this directory and the source are read only except for source build output.
# Never give this script a node home, mainnet keys or production state.
src="$(realpath "$1")"
here="$(cd "$(dirname "$0")" && pwd)"
export CGO_ENABLED=0 GOTOOLCHAIN=local
( cd "$src"; bash ./build.sh )
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cp -a "$src/core" "$work/core"
cp "$here/evidence_upgrade_lab.go.txt" "$work/core/app/evidence_upgrade_lab.go"
cp "$here/evidence_pq_regression_test.go.txt" "$work/core/app/evidence_pq_regression_test.go"
python3 - "$work/core/app/app.go" <<'PY'
import sys,pathlib
p=pathlib.Path(sys.argv[1])
s=p.read_text()
needle='if err := app.Load(loadLatest); err != nil {'
assert s.count(needle)==1 and 'app.installEvidenceReviewMigration()' not in s
p.write_text(s.replace(needle,'app.installEvidenceReviewMigration()\n\n\t'+needle))
PY
(
 cd "$work/core"
 go test -buildvcs=false -mod=readonly -trimpath ./app -run 'Test(PQEvidenceSignatureAndAge|EvidenceWindowReview)$' -v
 go build -buildvcs=false -mod=readonly -trimpath -ldflags '-s -w' -o "$work/tevrad-lab" ./cmd/tevrad
)
cp "$here/migration-lab.py" "$work/"
python3 -u "$work/migration-lab.py" "$src/build/tevrad" "$work/tevrad-lab"
cat "$work/migration-result.json"
