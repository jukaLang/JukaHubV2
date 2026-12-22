
package main

// webdom_module_live_test.go — APP-10: imports are live bindings, not copies.
//
// The transform is pure Go; this test runs its output in goja with a tiny
// linker that implements the same contract as webdom/85_scripts.js. It links
// two modules in a cycle, changes an exported `let` from one, and reads it
// through the other. It also pins the lexical half of the fix: a local
// variable and an object property with an imported name's spelling stay
// local/property reads, because the browser's own scope record resolves the
// name before the with-object is consulted.

import (
	"strconv"
	"testing"

	"github.com/dop251/goja"
)

func TestWebJSModLiveImportsAcrossCycle(t *testing.T) {
	vm := goja.New()
	exportsA, exportsB := vm.NewObject(), vm.NewObject()
	exports := map[string]*goja.Object{"a": exportsA, "b": exportsB}
	deps := map[string][]*goja.Object{"a": {exportsB}, "b": {exportsA}}

	makeContext := func(self string) *goja.Object {
		ctx := vm.NewObject()
		_ = ctx.Set("scope", func(call goja.FunctionCall) goja.Value {
			entries := call.Argument(0).ToObject(vm)
			scope := vm.NewObject()
			n := int(entries.Get("length").ToInteger())
			for i := 0; i < n; i++ {
				row := entries.Get(strconv.Itoa(i)).ToObject(vm)
				local := row.Get("0").String()
				idx := int(row.Get("1").ToInteger())
				name := row.Get("2").String()
				getter := vm.ToValue(func(goja.FunctionCall) goja.Value {
					dep := deps[self]
					if idx < 0 || idx >= len(dep) {
						return goja.Undefined()
					}
					ns := dep[idx]
					if name == "*" {
						return ns
					}
					return ns.Get(name)
				})
				setter := vm.ToValue(func(goja.FunctionCall) goja.Value {
					panic(vm.NewTypeError("Assignment to constant variable."))
				})
				if err := scope.DefineAccessorProperty(local, getter, setter, goja.FLAG_TRUE, goja.FLAG_TRUE); err != nil {
					t.Fatalf("define scope %s: %v", local, err)
				}
			}
			return scope
		})
		_ = ctx.Set("exp", func(call goja.FunctionCall) goja.Value {
			obj := call.Argument(0).ToObject(vm)
			for _, key := range obj.Keys() {
				if err := exports[self].DefineAccessorProperty(key, obj.Get(key), nil, goja.FLAG_TRUE, goja.FLAG_TRUE); err != nil {
					t.Fatalf("export %s: %v", key, err)
				}
			}
			return goja.Undefined()
		})
		_ = ctx.Set("imp", func(call goja.FunctionCall) goja.Value {
			i := int(call.Argument(0).ToInteger())
			if dep := deps[self]; i >= 0 && i < len(dep) {
				return dep[i]
			}
			return vm.NewObject()
		})
		_ = ctx.Set("reexp", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		_ = ctx.Set("star", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		_ = ctx.Set("dyn", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		_ = ctx.Set("meta", vm.NewObject())
		return ctx
	}

	run := func(name, src string) {
		code, _, err := webJSTransformModule(src)
		if err != nil {
			t.Fatalf("%s transform: %v", name, err)
		}
		value, err := vm.RunString(code)
		if err != nil {
			t.Fatalf("%s run: %v\n%s", name, err, code)
		}
		factory, ok := goja.AssertFunction(value)
		if !ok {
			t.Fatalf("%s did not produce a factory", name)
		}
		if _, err := factory(goja.Undefined(), makeContext(name)); err != nil {
			t.Fatalf("%s factory: %v", name, err)
		}
	}
	call := func(obj *goja.Object, name string) goja.Value {
		f, ok := goja.AssertFunction(obj.Get(name))
		if !ok {
			t.Fatalf("%s is not a function", name)
		}
		v, err := f(goja.Undefined())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return v
	}

	// B runs first. Its import of A is unresolved while B evaluates, which is
	// exactly the cycle the forwarding namespaces already allow.
	run("b", `
		import { read } from './a.js';
		export let count = 0;
		export default 3;
		export function bump() { count++; }
		export function readThroughA() { return read(); }
	`)
	run("a", `
		import { count as liveCount, bump } from './b.js';
		import three from './b.js';
		import * as b from './b.js';
		export let seen = liveCount;
		export function read() { return liveCount; }
		export function inc() { bump(); }
		export function defaultRead() { return three; }
		export function nsRead() { return b.count; }
		export function localShadow() { let count = 42; return count; }
		export function property() { const object = { count: 7 }; return object.count; }
	`)

	if got := exportsA.Get("seen").ToInteger(); got != 0 {
		t.Fatalf("seen before increment = %d, want 0", got)
	}
	if got := call(exportsA, "defaultRead").ToInteger(); got != 3 {
		t.Fatalf("defaultRead = %d, want 3", got)
	}
	if got := call(exportsA, "read").ToInteger(); got != 0 {
		t.Fatalf("read before increment = %d, want 0", got)
	}
	call(exportsB, "bump")
	if got := call(exportsA, "read").ToInteger(); got != 1 {
		t.Fatalf("read after bump = %d, want 1 (imported binding was a copy)", got)
	}
	if got := call(exportsA, "nsRead").ToInteger(); got != 1 {
		t.Fatalf("nsRead after bump = %d, want 1 (namespace was not live)", got)
	}
	call(exportsA, "inc")
	if got := call(exportsB, "readThroughA").ToInteger(); got != 2 {
		t.Fatalf("readThroughA after inc = %d, want 2 (cycle was not live)", got)
	}
	if got := call(exportsA, "localShadow").ToInteger(); got != 42 {
		t.Fatalf("localShadow = %d, want 42 (with-object shadowed a local)", got)
	}
	if got := call(exportsA, "property").ToInteger(); got != 7 {
		t.Fatalf("property = %d, want 7 (with-object shadowed a property name)", got)
	}
}
