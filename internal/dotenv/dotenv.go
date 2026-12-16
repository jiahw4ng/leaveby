// Package dotenv loads KEY=VALUE files (.env) into the environment, for the
// commands run by hand (cmd/try, cmd/ltasnapshot, and cmd/leaveby when run
// with make bot).
package dotenv

import (
	"bufio"
	"errors"
	"os"
	"strings"
)

// Load sets the variables in the file at path, without overriding ones
// already set. A missing file is not an error: the variables may come from
// the environment instead.
//
// Blank lines and lines starting with # are skipped, an "export " prefix is
// allowed, and a value may be wrapped in single or double quotes.
func Load(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		if _, set := os.LookupEnv(key); !set {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// parseLine reads one KEY=VALUE line; ok is false for blank lines,
// comments and lines without "=".
func parseLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	key, value, ok = strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(strings.TrimPrefix(key, "export "))
	return key, unquote(strings.TrimSpace(value)), key != ""
}

// unquote removes one pair of matching single or double quotes.
func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}
