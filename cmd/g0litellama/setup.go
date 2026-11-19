package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"golang.org/x/term"

	"g0litellama/internal/account"
	"g0litellama/internal/appboot"
	"g0litellama/internal/catalog"
	"g0litellama/internal/platform"
)

const commandUsage = "Usage: g0litellama [flags] [setup | paths [options] | check | account | set-password | api-key [--new]]"

type setupFolder struct {
	label   string
	flag    string
	setting platform.HostPathSetting
	update  **string
}

func setupFolders(host platform.HostConfiguration, update *platform.HostConfigurationUpdate) []setupFolder {
	return []setupFolder{
		{"Application home", "home", host.ApplicationHome, &update.ApplicationHome},
		{"Model folder", "models", host.ModelFolder, &update.ModelFolder},
		{"Runtime folder", "runtimes", host.RuntimeFolder, &update.RuntimeFolder},
		{"LiteRT-LM cache folder", "litert-cache", host.LiteRTCacheFolder, &update.LiteRTCacheFolder},
		{"llama.cpp cache folder", "llama-cache", host.LlamaCacheFolder, &update.LlamaCacheFolder},
	}
}

func runCommand(appRoot, addr string, allowUnsafeBind bool, args []string) error {
	command := args[0]
	switch command {
	case "setup", "paths", "check":
	default:
		return runAccountCommand(appRoot, args)
	}
	if command != "paths" && len(args) != 1 {
		return fmt.Errorf("usage: g0litellama [flags] %s", command)
	}
	if command == "setup" && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("setup requires a terminal. Use g0litellama set-password and g0litellama paths for non-interactive setup")
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	if command == "check" {
		return printSetupChecks(appRoot, executable)
	}
	if command == "paths" {
		return runPaths(appRoot, executable, args[1:])
	}
	service, err := appboot.NewHostConfigurationService(appRoot, executable)
	if err != nil {
		return err
	}
	host, err := service.Read()
	if err != nil {
		return err
	}
	if err := runSetup(service, host); err != nil {
		return err
	}
	if err := printSetupChecks(appRoot, executable); err != nil {
		return err
	}
	if host.ApplicationHome.OverrideActive {
		appRoot = host.ApplicationHome.Current
	}
	fmt.Printf("Start the core with %s\nOpen http://%s/\n", setupStartCommand(executable, appRoot, addr, allowUnsafeBind), addr)
	return nil
}

func runPaths(appRoot, executable string, args []string) error {
	var update platform.HostConfigurationUpdate
	options := flag.NewFlagSet("g0litellama paths", flag.ContinueOnError)
	for _, folder := range setupFolders(platform.HostConfiguration{}, &update) {
		options.Func(folder.flag, folder.label, func(path string) error {
			*folder.update = &path
			return nil
		})
	}
	if err := options.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if options.NArg() != 0 {
		return errors.New("paths accepts only folder options")
	}
	if options.NFlag() != 0 {
		service := platform.NewHostConfigurationService(platform.HostConfigurationOptions{})
		if err := service.Save(update); err != nil {
			return err
		}
	}
	service, err := appboot.NewHostConfigurationService(appRoot, executable)
	if err != nil {
		return err
	}
	host, err := service.Read()
	if err != nil {
		return err
	}
	for _, folder := range setupFolders(host, &update) {
		setting := folder.setting
		fmt.Printf("%s: %s (%s)\n", folder.label, setting.Current, setting.Source)
		if setting.RestartRequired {
			fmt.Printf("  Saved for next start: %s\n", setting.SavedNextStart)
		}
	}
	return nil
}

func runSetup(service *platform.HostConfigurationService, host platform.HostConfiguration) error {
	input := bufio.NewReader(os.Stdin)
	accounts := account.NewStore(host.ApplicationHome.Current)
	_, err := accounts.Load()
	newAccount := errors.Is(err, account.ErrNoAccount)
	var username, password string
	if newAccount {
		username, password, err = readCredentials(input)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var update platform.HostConfigurationUpdate
	changed := false
	for _, folder := range setupFolders(host, &update) {
		fmt.Fprintf(os.Stderr, "%s [%s]: ", folder.label, folder.setting.Current)
		path, err := readCredentialLine(input)
		if err != nil {
			return fmt.Errorf("read %s: %w", strings.ToLower(folder.label), err)
		}
		if strings.TrimSpace(path) != "" {
			*folder.update = &path
			changed = true
		}
	}
	if changed {
		updated, err := service.Update(update)
		if err != nil {
			return err
		}
		if updated.ApplicationHome.RestartRequired && update.ApplicationHome != nil && !updated.ApplicationHome.OverrideActive {
			if newAccount {
				accounts = account.NewStore(updated.ApplicationHome.SavedNextStart)
				if _, err := accounts.Load(); err == nil {
					return nil
				} else if !errors.Is(err, account.ErrNoAccount) {
					return err
				}
			} else {
				fmt.Println("Run g0litellama set-password for the new home before the next start.")
			}
		}
	}
	if newAccount {
		return accounts.Create(username, password)
	}
	return nil
}

func setupStartCommand(executable, appRoot, addr string, allowUnsafeBind bool) string {
	quote := func(value string) string {
		if runtime.GOOS == "windows" {
			return "'" + strings.ReplaceAll(value, "'", "''") + "'"
		}
		return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
	}
	command := quote(executable)
	if runtime.GOOS == "windows" {
		command = "& " + command
		if info, err := os.Stat("launch-g0litellama.ps1"); err == nil && !info.IsDir() {
			command = `.\launch-g0litellama.ps1 -Headless`
		}
	} else if info, err := os.Stat("launch-g0litellama.sh"); err == nil && !info.IsDir() {
		command = "./launch-g0litellama.sh"
		if runtime.GOOS == "darwin" {
			command += " --headless"
		}
	}
	if appRoot != "" {
		command += " -app-root " + quote(appRoot)
	}
	if addr != platform.DefaultListenAddr {
		command += " -addr " + quote(addr)
	}
	if allowUnsafeBind {
		command += " -allow-unsafe-bind"
	}
	return command + " -launch-runtime=false"
}

func printSetupChecks(appRoot, executable string) error {
	ctx := context.Background()
	candidates, uv, inv, err := appboot.SetupRuntimeCandidates(ctx, appRoot, executable)
	if err != nil {
		return err
	}
	switch uv {
	case "path":
		fmt.Println("uv: on the path")
	case "managed":
		fmt.Println("uv: managed copy present")
	default:
		fmt.Println("uv: downloaded on the first LiteRT-LM install")
	}
	fmt.Printf("Detected hardware: %s %s, %d logical CPU cores", inv.OS, inv.Architecture, inv.CPU.LogicalCores)
	if inv.CPU.Model != "" {
		fmt.Printf(" (%s)", inv.CPU.Model)
	}
	for _, gpu := range inv.GPUs {
		fmt.Printf(", %s", gpu.Name)
	}
	fmt.Println()
	fmt.Println("Runtime candidates for this host:")
	if len(candidates) == 0 {
		fmt.Println("  None")
	}
	for _, candidate := range candidates {
		switch {
		case candidate.UnavailableReason != "":
			fmt.Printf("  %s: %s\n", candidate.Label, candidate.UnavailableReason)
		case len(candidate.MissingPrerequisites) > 0:
			fmt.Printf("  %s: missing %s\n", candidate.Label, strings.Join(candidate.MissingPrerequisites, ", "))
		default:
			fmt.Printf("  %s\n", candidate.Label)
		}
	}
	fmt.Println("Recommended set:")
	for _, candidate := range candidates {
		if candidate.Recommended {
			fmt.Printf("  %s (%s)\n", candidate.Label, candidate.Key)
		}
	}
	for _, modelID := range catalog.DefaultSetupModelIDs() {
		fmt.Printf("  %s\n", modelID)
	}
	return nil
}
