package hookinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const manual = `local home = assert(os.getenv("HOME"))

local review = dofile(
    home .. "/.local/share/aur-diff-check/aur_diff_check.lua"
)

review.setup({
    review_bin = home .. "/.local/bin/aur-diff-review",
    api_key_file = home .. "/.config/aur-diff-check/openrouter.key",
})
`

func fixture(t *testing.T) Options {
	t.Helper()
	home := t.TempDir()
	opts, err := DefaultOptions(home, filepath.Join(home, "prefix with spaces"), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{opts.Module, opts.Reviewer} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("-- must never be executed by installer\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return opts
}
func config(t *testing.T, opts Options, body string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(opts.ConfigDir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opts.ConfigDir, "init.lua")
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return path
}
func contents(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func TestDefaultsRespectAbsoluteXDGAndIgnoreRelativeXDG(t *testing.T) {
	home := t.TempDir()
	opts, err := DefaultOptions(home, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if opts.ConfigDir != filepath.Join(home, ".config/yay") || opts.KeyFile != filepath.Join(home, ".config/aur-diff-check/openrouter.key") {
		t.Fatal(opts)
	}
	xdg := filepath.Join(home, "xdg")
	opts, err = DefaultOptions(home, "", xdg)
	if err != nil {
		t.Fatal(err)
	}
	if opts.ConfigDir != filepath.Join(xdg, "yay") || opts.KeyFile != filepath.Join(xdg, "aur-diff-check/openrouter.key") {
		t.Fatal(opts)
	}
	opts, err = DefaultOptions(home, "", "relative")
	if err != nil {
		t.Fatal(err)
	}
	if opts.ConfigDir != filepath.Join(home, ".config/yay") {
		t.Fatal("relative XDG was honored")
	}
	if _, err := DefaultOptions("relative", "", ""); err == nil {
		t.Fatal("relative HOME accepted")
	}
}
func TestInstallUpdateUninstallPreserveUserConfigurationAndModes(t *testing.T) {
	opts := fixture(t)
	original := "-- user config\nyay.opt.diff_menu = true\n-- no trailing newline"
	path := config(t, opts, original, 0640)
	result, err := Apply(opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.Backup == "" || string(contents(t, result.Backup)) != original {
		t.Fatal("missing original backup")
	}
	backupInfo, err := os.Stat(result.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if backupInfo.Mode().Perm() != 0600 {
		t.Fatal("backup is not private")
	}
	installed := contents(t, path)
	if !bytes.HasPrefix(installed, []byte(original)) || strings.Count(string(installed), Begin) != 1 {
		t.Fatal("user config changed or duplicate hook")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatal("permissions changed")
	}
	again, err := Apply(opts, false)
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.Changed || again.Backup != "" || !info.ModTime().Equal(current.ModTime()) {
		t.Fatal("install is not idempotent")
	}
	opts.KeyFile = filepath.Join(t.TempDir(), "private.key")
	update, err := Apply(opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if !update.Changed || !bytes.Equal(contents(t, update.Backup), installed) {
		t.Fatal("managed update lost backup")
	}
	if !bytes.Contains(contents(t, path), []byte(opts.KeyFile)) || !bytes.HasPrefix(contents(t, path), []byte(original)) {
		t.Fatal("update touched user config")
	}
	removed, err := Apply(opts, true)
	if err != nil {
		t.Fatal(err)
	}
	if !removed.Changed || string(contents(t, path)) != original {
		t.Fatal("uninstall did not restore exact user content")
	}
	result, err = Apply(opts, true)
	if err != nil || result.Changed {
		t.Fatal("uninstall is not idempotent", err)
	}
}
func TestNewFileDoesNotNeedOrReadCredential(t *testing.T) {
	opts := fixture(t)
	// A directory at the key path would fail credential loading. Only its path is used.
	if err := os.MkdirAll(opts.KeyFile, 0700); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.Backup != "" {
		t.Fatal(result)
	}
	info, err := os.Stat(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("new init.lua should be private")
	}
	if _, err := syntax(contents(t, result.Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(opts, true); err != nil {
		t.Fatal(err)
	}
	if len(contents(t, result.Path)) != 0 {
		t.Fatal("uninstall left an active block")
	}
}
func TestUninstallAbsentConfigurationDoesNotCreateIt(t *testing.T) {
	opts := fixture(t)
	if result, err := Apply(opts, true); err != nil || result.Changed {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(opts.ConfigDir); !os.IsNotExist(err) {
		t.Fatal("uninstall created config directory")
	}
}
func TestSymlinkedFileAndConfigDirectoryArePreserved(t *testing.T) {
	for _, kind := range []string{"file", "directory", "new-file-in-symlinked-directory"} {
		t.Run(kind, func(t *testing.T) {
			opts := fixture(t)
			dotfiles := t.TempDir()
			target := filepath.Join(dotfiles, "init.lua")
			if kind != "new-file-in-symlinked-directory" {
				if err := os.WriteFile(target, []byte("-- dotfiles\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(opts.ConfigDir), 0700); err != nil {
				t.Fatal(err)
			}
			var link string
			if kind == "file" {
				if err := os.MkdirAll(opts.ConfigDir, 0700); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(opts.ConfigDir, "init.lua")
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
			} else {
				link = opts.ConfigDir
				if err := os.Symlink(dotfiles, link); err != nil {
					t.Fatal(err)
				}
			}
			result, err := Apply(opts, false)
			if err != nil {
				t.Fatal(err)
			}
			if !result.Changed || !bytes.Contains(contents(t, target), []byte(Begin)) {
				t.Fatal("target not updated")
			}
			info, err := os.Lstat(link)
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("dotfile symlink replaced")
			}
			if _, err := Apply(opts, true); err != nil {
				t.Fatal(err)
			}
			if kind != "new-file-in-symlinked-directory" && string(contents(t, target)) != "-- dotfiles\n" {
				t.Fatal("user target not restored")
			}
		})
	}
}
func TestRefuseDanglingLinksLocksAndMalformedConfiguration(t *testing.T) {
	for _, kind := range []string{"dangling", "lock", "invalid-lua", "begin-only", "end-only", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			opts := fixture(t)
			path := config(t, opts, "-- original\n", 0600)
			switch kind {
			case "dangling":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), path); err != nil {
					t.Fatal(err)
				}
			case "lock":
				if err := os.WriteFile(path+".aur-diff-check.lock", nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "invalid-lua":
				if err := os.WriteFile(path, []byte("if broken"), 0600); err != nil {
					t.Fatal(err)
				}
			case "begin-only":
				if err := os.WriteFile(path, []byte(Begin+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "end-only":
				if err := os.WriteFile(path, []byte(End+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "duplicate":
				if err := os.WriteFile(path, append(block(opts), block(opts)...), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var before []byte
			if kind != "dangling" {
				before = contents(t, path)
			}
			if _, err := Apply(opts, false); err == nil {
				t.Fatal("unsafe config overwritten")
			}
			if kind != "dangling" && !bytes.Equal(contents(t, path), before) {
				t.Fatal("refusal changed configuration")
			}
		})
	}
}
func TestManualIntegrationRequiresExplicitConservativeAdoption(t *testing.T) {
	opts := fixture(t)
	path := config(t, opts, manual, 0644)
	if _, err := Apply(opts, false); err == nil {
		t.Fatal("duplicate manual integration enabled")
	}
	if string(contents(t, path)) != manual {
		t.Fatal("manual integration modified")
	}
	opts.AdoptManual = true
	result, err := Apply(opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || string(contents(t, result.Backup)) != manual {
		t.Fatal("adoption lost original")
	}
	if strings.Count(string(contents(t, path)), Begin) != 1 {
		t.Fatal("adoption did not produce one managed block")
	}
	opts = fixture(t)
	path = config(t, opts, "yay.opt.debug = true\n"+manual, 0600)
	opts.AdoptManual = true
	if _, err := Apply(opts, false); err == nil {
		t.Fatal("adopted unrelated user statements")
	}
	if !strings.HasPrefix(string(contents(t, path)), "yay.opt.debug = true") {
		t.Fatal("unrelated statements lost")
	}
}
func TestInstallerParsesButNeverExecutesUserLua(t *testing.T) {
	opts := fixture(t)
	marker := filepath.Join(t.TempDir(), "EXECUTED")
	original := "os.execute(" + luaString("touch "+marker) + ")\n"
	path := config(t, opts, original, 0600)
	if _, err := Apply(opts, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("user Lua executed")
	}
	if !bytes.HasPrefix(contents(t, path), []byte(original)) {
		t.Fatal("user Lua not preserved")
	}
}
func TestAtomicWriterRefusesConcurrentChange(t *testing.T) {
	opts := fixture(t)
	path := config(t, opts, "-- original\n", 0600)
	original, info, err := readCurrent(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("-- concurrent edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceUnchanged(path, path, original, info, []byte("-- replace\n"), 0600); err == nil {
		t.Fatal("concurrent edit overwritten")
	}
	if string(contents(t, path)) != "-- concurrent edit\n" {
		t.Fatal("concurrent edit lost")
	}
}
func TestAssetsMustExistBeforeConfigChangesButUninstallDoesNotNeedThem(t *testing.T) {
	opts := fixture(t)
	path := config(t, opts, "-- user\n", 0600)
	if err := os.Remove(opts.Module); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(opts, false); err == nil {
		t.Fatal("missing module enabled")
	}
	if string(contents(t, path)) != "-- user\n" {
		t.Fatal("missing asset changed config")
	}
	if _, err := Apply(opts, true); err != nil {
		t.Fatal(err)
	}
}
