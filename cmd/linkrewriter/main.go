// linkrewriter rewrites links inside a local content pack. All output is
// an in-memory overlay plus JSON reports; the pack on disk is never
// modified and no external network is contacted.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"linkrewriter/internal/engine"
	"linkrewriter/internal/mapping"
	"linkrewriter/internal/pack"
	"linkrewriter/internal/preview"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "preview":
		err = cmdPreview(os.Args[2:])
	case "import":
		err = cmdImport(os.Args[2:])
	case "replay":
		err = cmdReplay(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  linkrewriter run     -pack DIR -mappings FILE [-report FILE] [-journal FILE]
  linkrewriter preview -pack DIR -mappings FILE [-check]
  linkrewriter import  -pack DIR -mappings FILE -journal FILE
  linkrewriter replay  -pack DIR -journal FILE -mappings FILE [-out FILE]`)
}

func loadInputs(packDir, mappingsFile string) (*pack.Pack, *mapping.Store, error) {
	p, err := pack.Load(packDir)
	if err != nil {
		return nil, nil, err
	}
	store := mapping.NewStore()
	if mappingsFile != "" {
		data, err := os.ReadFile(mappingsFile)
		if err != nil {
			return nil, nil, fmt.Errorf("mappings: %w", err)
		}
		var entries []mapping.Entry
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, nil, fmt.Errorf("mappings: parse %s: %w", mappingsFile, err)
		}
		for _, e := range entries {
			if e.Source == "" {
				e.Source = "cli:" + mappingsFile
			}
			if err := store.Set(e); err != nil {
				fmt.Fprintln(os.Stderr, "warning:", err)
			}
		}
	}
	return p, store, nil
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	packDir := fs.String("pack", "", "content pack directory")
	mappingsFile := fs.String("mappings", "", "JSON file with old->new mappings")
	reportFile := fs.String("report", "", "write JSON report here")
	journalFile := fs.String("journal", "", "write JSON journal here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, store, err := loadInputs(*packDir, *mappingsFile)
	if err != nil {
		return err
	}
	eng := engine.New(p, store, nil, nil)
	eng.Snapshot("pre-run")
	report, err := eng.Run("cli:run")
	if err != nil {
		return err
	}
	if *reportFile != "" {
		data, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(*reportFile, data, 0o644); err != nil {
			return err
		}
	} else {
		data, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(data))
	}
	if *journalFile != "" {
		return eng.Journal().Save(*journalFile)
	}
	return nil
}

func cmdReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	packDir := fs.String("pack", "", "content pack directory")
	journalFile := fs.String("journal", "", "old journal file to replay")
	mappingsFile := fs.String("mappings", "", "JSON file with the old mappings")
	outFile := fs.String("out", "", "write the new journal here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := pack.Load(*packDir)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*mappingsFile)
	if err != nil {
		return fmt.Errorf("replay: %w", err)
	}
	var entries []mapping.Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("replay: parse %s: %w", *mappingsFile, err)
	}
	eng := engine.New(p, mapping.NewStore(), nil, nil)
	report, err := eng.Replay(*journalFile, entries)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
	if *outFile != "" {
		return eng.Journal().Save(*outFile)
	}
	return nil
}

func cmdPreview(args []string) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	packDir := fs.String("pack", "", "content pack directory")
	mappingsFile := fs.String("mappings", "", "JSON file with old->new mappings")
	check := fs.Bool("check", false, "verify link jumps and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, store, err := loadInputs(*packDir, *mappingsFile)
	if err != nil {
		return err
	}
	eng := engine.New(p, store, nil, nil)
	report, err := eng.Run("cli:preview")
	if err != nil {
		return err
	}
	srv, err := preview.New(eng, p, report)
	if err != nil {
		return err
	}
	defer srv.Close()
	if *check {
		broken := 0
		for _, c := range srv.Check() {
			status := "ok"
			if !c.OK {
				status = "BROKEN"
				broken++
			}
			fmt.Printf("%s -> %s [%s] %s\n", c.Page, c.Target, status, c.Note)
		}
		if broken > 0 {
			return fmt.Errorf("%d broken link(s)", broken)
		}
		return nil
	}
	srv.Start()
	fmt.Println("preview listening on", srv.URL(), "(loopback only; Ctrl-C to stop)")
	select {}
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	packDir := fs.String("pack", "", "content pack directory")
	mappingsFile := fs.String("mappings", "", "JSON file with old mappings to import")
	journalFile := fs.String("journal", "", "write JSON journal here")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := pack.Load(*packDir)
	if err != nil {
		return err
	}
	eng := engine.New(p, mapping.NewStore(), nil, nil)
	report, err := eng.ImportMappings(*mappingsFile)
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(data))
	if *journalFile != "" {
		return eng.Journal().Save(*journalFile)
	}
	return nil
}
