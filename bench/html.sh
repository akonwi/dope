#!/usr/bin/env bash
# Benchmark the generated renderer without a storefront checkout or database.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$root/bin"
work=$(mktemp -d "$root/bin/html-bench.XXXXXX")
trap 'rm -rf "$work"' EXIT
cp "$root/bench/html.ard" "$work/main.ard"
cd "$work"
{
  printf 'name = "htmlbench"\n'
  grep '^ard = ' "$root/ard.toml"
  printf '\n[dependencies]\ndope = { path = "../.." }\n'
} > ard.toml
ard build main.ard --out render
cd ard-out/go/build
cat > render_bench_test.go <<'GO'
package main

import "testing"

var markup string

func BenchmarkHTML(b *testing.B) {
	size := len(Render())
	b.Logf("%d bytes per page", size)
	b.SetBytes(int64(size))
	b.ReportAllocs()
	for b.Loop() {
		markup = Render()
	}
}
GO
go test -run='^$' -bench='^BenchmarkHTML$' -benchmem "$@"
