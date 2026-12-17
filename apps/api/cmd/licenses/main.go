// Command licenses checks the licenses of the Go modules compiled into cvops-api and
// writes their notices (CI and the API image: `make licenses-api`).
//
// It lists the modules the binary links (go list -deps), reads each one's license file
// from the module cache, tells the license from its text, and fails on a module without
// a license file, one it cannot tell, or one outside allowed. With -o it writes every
// notice, the Go standard library's included, to a file the image ships next to the
// binary: MIT and BSD ask that copies carry them.
//
//	go run ./cmd/licenses [-o THIRD_PARTY_NOTICES.txt]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// allowed are licenses compatible with distributing cvops-api under the AGPL-3.0.
var allowed = map[string]bool{
	"MIT": true, "ISC": true, "Apache-2.0": true, "BSD-2-Clause": true,
	"BSD-3-Clause": true, "0BSD": true, "MPL-2.0": true,
}

// The main package whose dependencies ship.
const binary = "./cmd/cvops-api"

var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying)(\.(md|txt))?$`)

type module struct {
	Path, Version, Dir string
	Main               bool
}

type pkg struct {
	Standard bool
	Module   *module
}

// identify tells a license from its text, or returns "".
func identify(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	switch {
	case strings.Contains(t, "Apache License") && strings.Contains(t, "Version 2.0"):
		return "Apache-2.0"
	case strings.Contains(t, "Mozilla Public License Version 2.0"):
		return "MPL-2.0"
	case strings.Contains(t, "Permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(t, "Redistribution and use in source and binary forms") &&
		(strings.Contains(t, "Neither the name") || strings.Contains(t, "names of its contributors")):
		return "BSD-3-Clause"
	case strings.Contains(t, "Redistribution and use in source and binary forms"):
		return "BSD-2-Clause"
	case strings.Contains(t, "Permission to use, copy, modify, and/or distribute this software for any purpose"):
		return "ISC"
	}
	return ""
}

func modules() ([]module, error) {
	out, err := exec.Command("go", "list", "-deps", "-json", binary).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("go list: %s", exit.Stderr)
		}
		return nil, err
	}
	seen := map[string]module{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if p.Standard || p.Module == nil || p.Module.Main {
			continue
		}
		seen[p.Module.Path] = *p.Module
	}
	mods := make([]module, 0, len(seen))
	for _, m := range seen {
		mods = append(mods, m)
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Path < mods[j].Path })
	return mods, nil
}

// license returns the text of the first license file in dir.
func license(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() && licenseFile.MatchString(e.Name()) {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			return string(b), err
		}
	}
	return "", nil
}

func main() {
	out := flag.String("o", "", "write the notices to this file")
	flag.Parse()

	mods, err := modules()
	if err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(2)
	}
	var notices strings.Builder
	notices.WriteString("Third-party notices of cvops-api: the Go modules compiled into the binary.\n" +
		"CVOps is licensed under the GNU AGPL-3.0; see THIRD_PARTY_LICENSES.md in the source.\n")
	if goLicense, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "LICENSE")); err == nil {
		fmt.Fprintf(&notices, "\n==== Go standard library (%s): BSD-3-Clause\n\n%s", runtime.Version(), goLicense)
	}
	var problems []string
	for _, m := range mods {
		text, err := license(m.Dir)
		id := identify(text)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", m.Path, err))
		case text == "":
			problems = append(problems, m.Path+": no license file")
		case id == "":
			problems = append(problems, m.Path+": license not recognised (read it, then extend identify)")
		case !allowed[id]:
			problems = append(problems, fmt.Sprintf("%s: %s is not allowed", m.Path, id))
		}
		fmt.Printf("%s %s: %s\n", m.Path, m.Version, or(id, "?"))
		fmt.Fprintf(&notices, "\n==== %s %s: %s\n\n%s", m.Path, m.Version, id, text)
	}
	fmt.Fprintf(os.Stderr, "%d modules checked\n", len(mods))
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "license check:", p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(notices.String()), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "licenses:", err)
			os.Exit(2)
		}
	}
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
