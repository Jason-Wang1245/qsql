// Command qsql is a terminal SQL client.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"qsql/internal/config"
	"qsql/internal/db"
	_ "qsql/internal/db/postgres" // register drivers
	"qsql/internal/ui"
)

var version = "dev"

func main() {
	defPath, err := config.DefaultPath()
	if err != nil {
		fail(err)
	}
	cfgPath := flag.String("config", defPath, "path to the saved-connections file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("qsql", version)
		return
	}

	store, err := config.Open(*cfgPath)
	if err != nil {
		fail(fmt.Errorf("reading %s: %w", *cfgPath, err))
	}
	driver, err := db.Get("postgres")
	if err != nil {
		fail(err)
	}
	if _, err := tea.NewProgram(ui.New(store, driver)).Run(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "qsql:", err)
	os.Exit(1)
}
