package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"zypper/internal/app"
	"zypper/internal/config"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfgPath, err := config.ConfigPath()
	if err != nil {
		return err
	}

	args, cfgPath, err = parseGlobalConfigPath(args, cfgPath)
	if err != nil {
		return err
	}

	if len(args) == 0 {
		printUsage(cfgPath)
		return nil
	}

	switch args[0] {
	case "help", "-h", "--help":
		printUsage(cfgPath)
		return nil
	case "init":
		return runInit(cfgPath, args[1:])
	case "doctor":
		return runDoctor(cfgPath)
	case "record":
		return runRecord(cfgPath)
	case "watch":
		return runWatch(cfgPath)
	case "config-path":
		fmt.Println(cfgPath)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func parseGlobalConfigPath(args []string, defaultPath string) ([]string, string, error) {
	if len(args) >= 2 && args[0] == "--config" {
		p := strings.TrimSpace(args[1])
		if p == "" {
			return nil, "", errors.New("--config path cannot be empty")
		}
		return args[2:], p, nil
	}
	return args, defaultPath, nil
}

func runInit(cfgPath string, args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	force := fs.Bool("force", false, "overwrite existing config")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *force {
		if err := config.Save(cfgPath, config.Default()); err != nil {
			return err
		}
		fmt.Println("Wrote config:", cfgPath)
		return nil
	}

	created, err := config.InitIfMissing(cfgPath)
	if err != nil {
		return err
	}
	if created {
		fmt.Println("Created config:", cfgPath)
	} else {
		fmt.Println("Config already exists:", cfgPath)
	}
	return nil
}

func runDoctor(cfgPath string) error {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return err
	}

	checks := app.RunDoctor(cfg)
	failed := 0
	for _, c := range checks {
		status := "OK"
		if !c.OK {
			status = "FAIL"
			failed++
		}
		fmt.Printf("[%s] %-22s %s\n", status, c.Name, c.Detail)
	}

	if failed > 0 {
		return fmt.Errorf("doctor found %d failing checks", failed)
	}
	return nil
}

func runRecord(cfgPath string) error {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return err
	}

	service, err := app.NewService(cfg)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return service.RecordInteractive(ctx, os.Stdin, os.Stdout)
}

func runWatch(cfgPath string) error {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return err
	}

	service, err := app.NewService(cfg)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return service.Watch(ctx, os.Stdout)
}

func loadConfig(path string) (config.Config, error) {
	cfg, err := config.Load(path)
	if err == nil {
		return cfg, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return config.Config{}, fmt.Errorf("config not found at %s (run: zypper init)", path)
	}
	return config.Config{}, err
}

func printUsage(cfgPath string) {
	fmt.Printf(`zypper - Linux voice dictation CLI

Usage:
  zypper [--config PATH] <command>

Commands:
  init         Create default config
  init --force Overwrite config with defaults
  doctor       Check local dependencies and permissions
  record       Press Enter to start/stop one dictation turn
  watch        Global hotkey toggle mode via /dev/input/event*
  config-path  Print default config path

Default config path:
  %s
`, cfgPath)
}
