package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"s1panel/internal/config"
	"s1panel/internal/icons"
	"s1panel/internal/theme"
	"s1panel/internal/widgets"
)

// iconsCmd: `s1panel icons list|fetch [--theme X] [--dir D]` (plan §6).
func iconsCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "list" && args[0] != "fetch") {
		fmt.Fprintln(stderr, "usage: s1panel icons list|fetch [--config C] [--theme T] [--dir D] [--force]")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("icons "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "/etc/s1panel/config.yaml", "config file")
	themeArg := fs.String("theme", "", "theme name or path (default: themes.default)")
	dir := fs.String("dir", "", "target icons directory (default: first icons.dirs entry)")
	force := fs.Bool("force", false, "download even if the icon exists locally")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	die := func(f string, a ...any) int { fmt.Fprintf(stderr, "s1panel icons: "+f+"\n", a...); return 1 }
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return die("%v", err)
	}
	p, err := resolveTheme(cfg, *themeArg)
	if err != nil {
		return die("%v", err)
	}
	th, err := theme.Load(p)
	if err != nil {
		return die("%v", err)
	}
	list := widgets.ThemeIcons(th)
	res := &icons.Resolver{Dirs: cfg.Icons.Dirs, Cache: cfg.Icons.Cache}
	if sub == "list" {
		for _, s := range list {
			state := "missing"
			if _, ok := res.Local(s); ok {
				state = "ok"
			}
			fmt.Fprintf(stdout, "%-8s %s\n", state, s)
		}
		return 0
	}
	target := *dir
	if target == "" {
		if len(cfg.Icons.Dirs) == 0 {
			return die("no --dir and icons.dirs is empty")
		}
		target = cfg.Icons.Dirs[0]
	}
	failed := 0
	for _, s := range list {
		if _, ok := res.Local(s); ok && !*force {
			fmt.Fprintf(stdout, "skip     %s\n", s)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		b, err := icons.Fetch(ctx, nil, s)
		cancel()
		if err == nil {
			err = icons.Save(target, s, b)
		}
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "FAIL     %s: %v\n", s, err)
			continue
		}
		fmt.Fprintf(stdout, "ok       %s\n", s)
	}
	if failed > 0 {
		return die("%d icon(s) failed", failed)
	}
	return 0
}
