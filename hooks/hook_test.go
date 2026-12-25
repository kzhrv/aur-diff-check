package hooks_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func TestAdapterOnlyPassesYayInputAndExplicitlyApproves(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "reviewer's tool ; false")
	result := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\0' \"$@\" > " + shellQuote(result) + "\n"
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	L := lua.NewState()
	defer L.Close()
	yay, opt := L.NewTable(), L.NewTable()
	yay.RawSetString("opt", opt)
	var callback *lua.LFunction
	yay.RawSetString("create_autocmd", L.NewFunction(func(state *lua.LState) int {
		if state.CheckString(1) != "AURReview" {
			t.Fatal("wrong hook")
		}
		callback = state.CheckTable(2).RawGetString("callback").(*lua.LFunction)
		return 0
	}))
	yay.RawSetString("abort", L.NewFunction(func(state *lua.LState) int { state.RaiseError("%s", state.CheckString(1)); return 0 }))
	L.SetGlobal("yay", yay)
	if err := L.DoString(`module=dofile("aur_diff_check.lua")`); err != nil {
		t.Fatal(err)
	}
	setup := L.GetGlobal("module").(*lua.LTable).RawGetString("setup").(*lua.LFunction)
	options := L.NewTable()
	options.RawSetString("review_bin", lua.LString(binary))
	options.RawSetString("api_key_file", lua.LString("/trusted/key"))
	if err := L.CallByParam(lua.P{Fn: setup, NRet: 0, Protect: true}, options); err != nil {
		t.Fatal(err)
	}
	if opt.RawGetString("diff_menu") != lua.LNil {
		t.Fatal("adapter should not alter yay's menu options")
	}
	event, data := L.NewTable(), L.NewTable()
	path := "/tmp/quote'; echo INJECTED; #/review.json"
	data.RawSetString("review_path", lua.LString(path))
	event.RawSetString("data", data)
	if err := L.CallByParam(lua.P{Fn: callback, NRet: 1, Protect: true}, event); err != nil {
		t.Fatal(err)
	}
	if L.Get(-1) != lua.LTrue {
		t.Fatal("missing explicit approval")
	}
	L.Pop(1)
	raw, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	got := bytes.Split(bytes.TrimSuffix(raw, []byte{0}), []byte{0})
	want := []string{"--api-key-file", "/trusted/key", "--input", path}
	if len(got) != len(want) {
		t.Fatalf("argument injection: %q", got)
	}
	for i := range want {
		if string(got[i]) != want[i] {
			t.Fatalf("bad argument %d: %q", i, got[i])
		}
	}
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := L.CallByParam(lua.P{Fn: callback, NRet: 1, Protect: true}, event); err == nil || !strings.Contains(err.Error(), "review aborted or failed") {
		t.Fatal("denial was not propagated")
	}
	if err := L.CallByParam(lua.P{Fn: setup, NRet: 0, Protect: true}, options); err == nil {
		t.Fatal("duplicate hook allowed")
	}
}
