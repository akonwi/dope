package main

import (
	"slices"
	"testing"

	"github.com/akonwi/ard/compiler/air"
)

// Only public top-level fn declarations are procedures. AIR's module
// function list also holds the closures and nested functions lowering lifts
// out of bodies, methods, and static functions. (Test functions aren't
// lowered at all here, but are excluded either way.)
func TestProcedureSelection(t *testing.T) {
	_, m := loadTestApp(t, `
let doubler: fn(Int) Int = fn(x: Int) Int { x * 2 }

struct Counter { n: Int }

fn Counter::new() Counter { Counter{n: 0} }

impl Counter {
  fn add(k: Int) Int { self.n + k }
}

fn ping() Str { "pong" }

private fn secret() Int { 1 }

fn outer(value: Int) Int {
  fn inner() Int { value }
  inner() + secret()
}

fn scaled(k: Int) [Int] {
  List::map([1, 2], fn(v: Int) Int { v * k })
}

fn anon_func_1_1(x: Int) Int { x + 1 }

test fn checks() Void!Str {
  let h = fn(x: Int) Int { x }
  if h(1) == 1 { Result::ok(()) } else { Result::err("bad") }
}
`)
	var got []string
	for _, p := range m.Procs {
		got = append(got, p.Name)
	}
	slices.Sort(got)
	want := []string{"anon_func_1_1", "outer", "ping", "scaled"}
	if !slices.Equal(got, want) {
		t.Errorf("procedures = %v, want %v", got, want)
	}

	// The module really does hold the other kinds, so the selection above
	// is filtering them out rather than never seeing them.
	names := map[string]bool{}
	closures := 0
	for _, fn := range m.Prog.Functions {
		if m.Prog.Modules[fn.Module].Path != "shop/rpc/orders" {
			continue
		}
		names[fn.Name] = true
		if fn.Kind == air.FunctionClosure {
			closures++
		}
	}
	for _, name := range []string{"Counter::new", "Counter.add", "inner", "secret"} {
		if !names[name] {
			t.Errorf("AIR module lacks %s; the test no longer covers it", name)
		}
	}
	if closures == 0 {
		t.Error("AIR module has no closures; the test no longer covers them")
	}
}
