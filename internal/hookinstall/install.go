package hookinstall

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type Options struct {
	ConfigDir   string
	Module      string
	Reviewer    string
	KeyFile     string
	AdoptManual bool
}
type Result struct {
	Path    string
	Backup  string
	Changed bool
	Warning string
}

const maxConfigBytes int64 = 4 << 20

// DefaultOptions obeys XDG only for absolute XDG_CONFIG_HOME values.
func DefaultOptions(home, prefix, xdg string) (Options, error) {
	if !filepath.IsAbs(home) || strings.ContainsRune(home, 0) {
		return Options{}, errors.New("HOME must be an absolute path")
	}
	if prefix == "" {
		prefix = filepath.Join(home, ".local")
	}
	root := xdg
	if !filepath.IsAbs(root) {
		root = filepath.Join(home, ".config")
	}
	return Options{ConfigDir: filepath.Join(root, "yay"), Module: filepath.Join(prefix, "share", "aur-diff-check", "aur_diff_check.lua"),
		Reviewer: filepath.Join(prefix, "bin", "aur-diff-review"), KeyFile: filepath.Join(root, "aur-diff-check", "openrouter.key")}, nil
}

func Apply(opts Options, remove bool) (Result, error) {
	result := Result{Path: filepath.Join(opts.ConfigDir, "init.lua")}
	for _, path := range []string{opts.ConfigDir, opts.Module, opts.Reviewer, opts.KeyFile} {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return result, errors.New("hook configuration paths must be absolute and contain no NUL bytes")
		}
	}
	if !remove {
		module, err := os.Stat(opts.Module)
		if err != nil || !module.Mode().IsRegular() {
			return result, errors.New("installed Lua adapter not found; run make install first or correct --prefix")
		}
		reviewer, err := os.Stat(opts.Reviewer)
		if err != nil || !reviewer.Mode().IsRegular() || reviewer.Mode().Perm()&0111 == 0 {
			return result, errors.New("installed aur-diff-review executable not found; run make install first or correct --prefix")
		}
	} else if opts.AdoptManual {
		return result, errors.New("--adopt-manual applies only to installation")
	}

	directory, err := os.Stat(opts.ConfigDir)
	if errors.Is(err, os.ErrNotExist) {
		if remove {
			return result, nil
		}
		if err := os.MkdirAll(opts.ConfigDir, 0700); err != nil {
			return result, err
		}
	} else if err != nil {
		return result, err
	} else if !directory.IsDir() {
		return result, errors.New("yay config-dir must be a directory")
	}
	target := result.Path
	if _, err := os.Lstat(target); err == nil {
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			return result, errors.New("init.lua is a dangling or unreadable symlink; left unchanged")
		}
		target = resolved // Preserve both file and directory dotfile-manager symlinks.
	} else if errors.Is(err, os.ErrNotExist) {
		parent, err := filepath.EvalSymlinks(opts.ConfigDir)
		if err != nil {
			return result, err
		}
		target = filepath.Join(parent, "init.lua")
	} else {
		return result, err
	}

	lock, err := os.OpenFile(target+".aur-diff-check.lock", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return result, errors.New("cannot acquire init.lua installer lock; another operation or a stale .aur-diff-check.lock may exist")
	}
	lock.Close()
	defer os.Remove(target + ".aur-diff-check.lock")
	original, info, err := readCurrent(target)
	if err != nil {
		return result, err
	}
	if remove && info == nil {
		return result, nil
	}
	if info != nil {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Geteuid() {
			return result, errors.New("refusing to modify an init.lua owned by another user")
		}
	}
	updated, changed, err := transform(original, opts, remove)
	if err != nil {
		return result, err
	}
	if !changed {
		return result, nil
	}

	if info != nil {
		backup, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".aur-diff-check.bak-*")
		if err != nil {
			return result, err
		}
		result.Backup = backup.Name()
		_, writeErr := backup.Write(original)
		syncErr := backup.Sync()
		closeErr := backup.Close()
		if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
			_ = os.Remove(result.Backup)
			result.Backup = ""
			return result, err
		}
	}
	mode := os.FileMode(0600)
	if info != nil {
		mode = info.Mode().Perm()
	}
	if err := replaceUnchanged(result.Path, target, original, info, updated, mode); err != nil {
		return result, err
	}
	result.Changed = true
	if directory, err := os.Open(filepath.Dir(target)); err == nil {
		err = directory.Sync()
		_ = directory.Close()
		if err != nil {
			result.Warning = "configuration updated, but parent-directory sync failed"
		}
	} else {
		result.Warning = "configuration updated, but parent directory could not be synced"
	}
	return result, nil
}

func readCurrent(path string) ([]byte, os.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errors.New("cannot read init.lua without following a new symlink")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errors.New("init.lua must be a regular file or a symlink to one")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > maxConfigBytes {
		return nil, nil, errors.New("init.lua exceeds 4 MiB; configuration left unchanged")
	}
	return data, info, nil
}

func replaceUnchanged(configPath, target string, original []byte, info os.FileInfo, updated []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".init.lua.aur-diff-check.tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(mode); err != nil {
		file.Close()
		return err
	}
	_, writeErr := file.Write(updated)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	// Detect changes made since the original was read, including symlink retargeting.
	resolved, err := filepath.EvalSymlinks(configPath)
	if info == nil {
		if !errors.Is(err, os.ErrNotExist) {
			return errors.New("init.lua appeared concurrently; left unchanged")
		}
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(configPath))
		if parentErr != nil || parent != filepath.Dir(target) {
			return errors.New("yay configuration directory changed during installation; left unchanged")
		}
		// Linux RENAME_NOREPLACE closes the race when creating a previously absent file.
		if err := unix.Renameat2(unix.AT_FDCWD, file.Name(), unix.AT_FDCWD, target, unix.RENAME_NOREPLACE); err != nil {
			return fmt.Errorf("cannot create init.lua without replacing another file: %w", err)
		}
	} else {
		if err != nil || resolved != target {
			return errors.New("init.lua symlink changed during installation; left unchanged")
		}
		current, currentInfo, err := readCurrent(target)
		if err != nil || currentInfo == nil || !os.SameFile(info, currentInfo) || currentInfo.Mode().Perm() != info.Mode().Perm() || !bytes.Equal(current, original) {
			return errors.New("init.lua changed during installation; left unchanged")
		}
		if err := os.Rename(file.Name(), target); err != nil {
			return err
		}
	}
	return nil
}
