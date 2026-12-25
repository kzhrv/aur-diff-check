// Package hookinstall manages only a marked block in trusted yay configuration.
// Lua is parsed, never executed. Credentials are referenced by path, never read.
package hookinstall

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

const Begin = "-- >>> aur-diff-check yay hook (managed)"
const End = "-- <<< aur-diff-check yay hook (managed)"

// Decimal byte escapes work in Lua 5.1; Go's \x and \u escapes do not.
func luaString(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, b := range []byte(value) {
		switch {
		case b == '"' || b == '\\':
			out.WriteByte('\\')
			out.WriteByte(b)
		case b < 32 || b > 126:
			fmt.Fprintf(&out, "\\%03d", b)
		default:
			out.WriteByte(b)
		}
	}
	out.WriteByte('"')
	return out.String()
}

const ownedSeparator = "-- aur-diff-check: owns preceding newline"

func block(opts Options, ownsSeparator ...bool) []byte {
	separator := ""
	if len(ownsSeparator) > 0 && ownsSeparator[0] {
		separator = ownedSeparator + "\n"
	}
	return []byte(Begin + "\n" + separator +
		"-- Managed by aur-diff-hook. Re-run install to update; uninstall removes only this block.\n" +
		"do\n" +
		"  local review = dofile(" + luaString(opts.Module) + ")\n" +
		"  review.setup({\n" +
		"    review_bin = " + luaString(opts.Reviewer) + ",\n" +
		"    api_key_file = " + luaString(opts.KeyFile) + ",\n" +
		"  })\n" +
		"end\n" + End + "\n")
}

type span struct{ start, end int }

// Recognize marker comments only outside quoted/long strings and long comments.
func managedSpan(data []byte) (span, bool, error) {
	begin, end, beginEnd := -1, -1, -1
	ownsSeparator := false
	lineStart := 0
	for i := 0; i < len(data); {
		if data[i] == '\n' {
			lineStart = i + 1
			i++
			continue
		}
		if data[i] == '"' || data[i] == '\'' {
			quote := data[i]
			i++
			for i < len(data) {
				if data[i] == '\\' {
					i += 2
					continue
				}
				if data[i] == quote {
					i++
					break
				}
				if data[i] == '\n' {
					lineStart = i + 1
				}
				i++
			}
			continue
		}
		if data[i] == '[' {
			if next, ok := skipLong(data, i); ok {
				if at := bytes.LastIndexByte(data[i:next], '\n'); at >= 0 {
					lineStart = i + at + 1
				}
				i = next
				continue
			}
		}
		if i+1 < len(data) && data[i] == '-' && data[i+1] == '-' {
			if next, ok := skipLong(data, i+2); ok {
				if at := bytes.LastIndexByte(data[i:next], '\n'); at >= 0 {
					lineStart = i + at + 1
				}
				i = next
				continue
			}
			next := bytes.IndexByte(data[i:], '\n')
			if next < 0 {
				next = len(data)
			} else {
				next += i + 1
			}
			marker := strings.TrimSpace(string(data[i:next]))
			wholeLine := strings.TrimSpace(string(data[lineStart:i])) == ""
			if wholeLine && marker == Begin {
				if begin >= 0 || end >= 0 {
					return span{}, false, errors.New("duplicate or out-of-order managed hook markers; configuration left unchanged")
				}
				begin = lineStart
				beginEnd = next
			}
			if wholeLine && marker == ownedSeparator && lineStart == beginEnd {
				ownsSeparator = true
			}
			if wholeLine && marker == End {
				if begin < 0 || end >= 0 {
					return span{}, false, errors.New("unmatched or duplicate managed hook marker; configuration left unchanged")
				}
				end = next
			}
			i = next
			if i > 0 && data[i-1] == '\n' {
				lineStart = i
			}
			continue
		}
		i++
	}
	if begin < 0 && end < 0 {
		return span{}, false, nil
	}
	if begin < 0 || end < 0 {
		return span{}, false, errors.New("incomplete managed hook block; configuration left unchanged")
	}
	// Our insertion adds this separator; removing it restores preceding bytes.
	if ownsSeparator && begin > 0 && data[begin-1] == '\n' {
		begin--
	}
	return span{begin, end}, true, nil
}
func skipLong(data []byte, start int) (int, bool) {
	if start >= len(data) || data[start] != '[' {
		return 0, false
	}
	i := start + 1
	for i < len(data) && data[i] == '=' {
		i++
	}
	if i >= len(data) || data[i] != '[' {
		return 0, false
	}
	closing := []byte("]" + string(data[start+1:i]) + "]")
	at := bytes.Index(data[i+1:], closing)
	if at < 0 {
		return len(data), true
	}
	return i + 1 + at + len(closing), true
}
func syntax(data []byte) ([]ast.Stmt, error) {
	chunk, err := parse.Parse(bytes.NewReader(data), "yay init.lua")
	if err != nil {
		return nil, errors.New("yay init.lua is not valid Lua 5.1; configuration left unchanged")
	}
	return chunk, nil
}

// Conservative duplicate detection. A matching string outside the owned block
// is treated as user-managed configuration, never silently overwritten.
func unmanagedReference(chunk []ast.Stmt) bool {
	var walk func(reflect.Value) bool
	walk = func(value reflect.Value) bool {
		if !value.IsValid() {
			return false
		}
		if value.CanInterface() {
			if literal, ok := value.Interface().(*ast.StringExpr); ok && literal != nil {
				return strings.Contains(literal.Value, "aur_diff_check") || strings.Contains(literal.Value, "aur-diff-review")
			}
		}
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !value.IsNil() {
				return walk(value.Elem())
			}
		case reflect.Struct:
			for i := 0; i < value.NumField(); i++ {
				if walk(value.Field(i)) {
					return true
				}
			}
		case reflect.Slice:
			for i := 0; i < value.Len(); i++ {
				if walk(value.Index(i)) {
					return true
				}
			}
		}
		return false
	}
	return walk(reflect.ValueOf(chunk))
}

// Recognize precisely the standalone three-statement manual snippet documented
// before the installer existed. Other Lua statements/options are never adopted.
func knownManual(chunk []ast.Stmt) bool {
	if len(chunk) != 3 {
		return false
	}
	home, ok := chunk[0].(*ast.LocalAssignStmt)
	if !ok || len(home.Names) != 1 || home.Names[0] != "home" || len(home.Exprs) != 1 {
		return false
	}
	assertion, ok := home.Exprs[0].(*ast.FuncCallExpr)
	if !ok || !ident(assertion.Func, "assert") || len(assertion.Args) != 1 {
		return false
	}
	getenv, ok := assertion.Args[0].(*ast.FuncCallExpr)
	if !ok || !attr(getenv.Func, "os", "getenv") || len(getenv.Args) != 1 || !literal(getenv.Args[0], "HOME") {
		return false
	}
	review, ok := chunk[1].(*ast.LocalAssignStmt)
	if !ok || len(review.Names) != 1 || review.Names[0] != "review" || len(review.Exprs) != 1 {
		return false
	}
	load, ok := review.Exprs[0].(*ast.FuncCallExpr)
	if !ok || !ident(load.Func, "dofile") || len(load.Args) != 1 || !homePath(load.Args[0], "/.local/share/aur-diff-check/aur_diff_check.lua") {
		return false
	}
	statement, ok := chunk[2].(*ast.FuncCallStmt)
	if !ok {
		return false
	}
	setup, ok := statement.Expr.(*ast.FuncCallExpr)
	if !ok || !attr(setup.Func, "review", "setup") || len(setup.Args) != 1 {
		return false
	}
	options, ok := setup.Args[0].(*ast.TableExpr)
	if !ok || len(options.Fields) != 2 {
		return false
	}
	found := map[string]bool{}
	for _, field := range options.Fields {
		key, ok := field.Key.(*ast.StringExpr)
		if !ok || found[key.Value] {
			return false
		}
		switch key.Value {
		case "review_bin":
			if !homePath(field.Value, "/.local/bin/aur-diff-review") {
				return false
			}
		case "api_key_file":
			if !homePath(field.Value, "/.config/aur-diff-check/openrouter.key") {
				return false
			}
		default:
			return false
		}
		found[key.Value] = true
	}
	return found["review_bin"] && found["api_key_file"]
}
func ident(expr ast.Expr, name string) bool {
	value, ok := expr.(*ast.IdentExpr)
	return ok && value.Value == name
}
func literal(expr ast.Expr, text string) bool {
	value, ok := expr.(*ast.StringExpr)
	return ok && value.Value == text
}
func attr(expr ast.Expr, object, key string) bool {
	value, ok := expr.(*ast.AttrGetExpr)
	return ok && ident(value.Object, object) && literal(value.Key, key)
}
func homePath(expr ast.Expr, path string) bool {
	value, ok := expr.(*ast.StringConcatOpExpr)
	return ok && ident(value.Lhs, "home") && literal(value.Rhs, path)
}

func insertionPoint(data []byte, chunk []ast.Stmt) (int, error) {
	if len(chunk) == 0 {
		return len(data), nil
	}
	statement, ok := chunk[len(chunk)-1].(*ast.ReturnStmt)
	if !ok {
		return len(data), nil
	}
	line := 1
	offset := 0
	for line < statement.Line() {
		next := bytes.IndexByte(data[offset:], '\n')
		if next < 0 {
			return 0, errors.New("cannot locate top-level return safely")
		}
		offset += next + 1
		line++
	}
	tail := bytes.TrimLeft(data[offset:], " \t\r")
	keyword := bytes.HasPrefix(tail, []byte("return"))
	if len(tail) > 6 {
		next := tail[6]
		keyword = keyword && !(next == '_' || next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' || next >= '0' && next <= '9')
	}
	if !keyword {
		return 0, errors.New("put the top-level return on its own line before installing the hook")
	}
	return offset, nil
}

func transform(original []byte, opts Options, remove bool) ([]byte, bool, error) {
	chunk, err := syntax(original)
	if err != nil {
		return nil, false, err
	}
	owned, found, err := managedSpan(original)
	if err != nil {
		return nil, false, err
	}
	remainder := original
	if found {
		remainder = append(append([]byte(nil), original[:owned.start]...), original[owned.end:]...)
	}
	restChunk, err := syntax(remainder)
	if err != nil {
		return nil, false, err
	}
	if unmanagedReference(restChunk) {
		if !remove && opts.AdoptManual && !found && knownManual(chunk) {
			result := block(opts)
			if _, err := syntax(result); err != nil {
				return nil, false, err
			}
			return result, !bytes.Equal(result, original), nil
		}
		return nil, false, errors.New("unmanaged aur-diff-check integration found; left unchanged (use --adopt-manual only for the standalone documented snippet, or mark that block explicitly)")
	}
	if remove {
		if !found {
			return original, false, nil
		}
		return remainder, !bytes.Equal(remainder, original), nil
	}
	var result []byte
	if found {
		// Keep the owned separator so repeated install/uninstall is byte-stable.
		result = append(result, original[:owned.start]...)
		if owned.start > 0 {
			result = append(result, '\n')
		}
		result = append(result, block(opts, owned.start > 0)...)
		result = append(result, original[owned.end:]...)
	} else {
		position, err := insertionPoint(original, chunk)
		if err != nil {
			return nil, false, err
		}
		result = append(result, original[:position]...)
		if position > 0 {
			result = append(result, '\n')
		}
		result = append(result, block(opts, position > 0)...)
		result = append(result, original[position:]...)
	}
	if _, err := syntax(result); err != nil {
		return nil, false, err
	}
	return result, !bytes.Equal(result, original), nil
}
