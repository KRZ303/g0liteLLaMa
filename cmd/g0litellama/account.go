package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"g0litellama/internal/account"
	"g0litellama/internal/platform"
)

func runAccountCommand(appRoot string, args []string) error {
	command := args[0]
	rotateKey := command == "api-key" && len(args) == 2 && args[1] == "--new"
	if (command != "account" && command != "set-password" && command != "api-key") || (len(args) != 1 && !rotateKey) {
		return errors.New(commandUsage)
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	root, err := platform.ResolveApplicationRoot(appRoot, executable)
	if err != nil {
		return err
	}
	accounts := account.NewStore(root)
	if command == "set-password" {
		username, password, err := readCredentials(bufio.NewReaderSize(os.Stdin, account.MaxPasswordBytes+2))
		if err != nil {
			return err
		}
		return accounts.SetPassword(username, password)
	}
	if rotateKey {
		key, err := accounts.RotateAPIKey()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, key)
		return err
	}
	record, err := accounts.Load()
	if err != nil {
		return err
	}
	if command == "account" {
		_, err = fmt.Fprintln(os.Stdout, record.Username)
	} else {
		_, err = fmt.Fprintln(os.Stdout, record.APIKey)
	}
	return err
}

func readCredentials(input *bufio.Reader) (string, string, error) {
	fd := int(os.Stdin.Fd())
	terminal := term.IsTerminal(fd)
	if terminal {
		fmt.Fprint(os.Stderr, "Username: ")
	}
	username, err := readCredentialLine(input)
	if err != nil {
		return "", "", errors.New("read username")
	}
	if terminal {
		fmt.Fprint(os.Stderr, "Password: ")
		password, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", "", errors.New("read password")
		}
		return username, string(password), nil
	}
	password, err := readCredentialLine(input)
	if err != nil {
		return "", "", errors.New("read password")
	}
	return username, password, nil
}

func readCredentialLine(input *bufio.Reader) (string, error) {
	line, err := input.ReadSlice('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(line) != 0) {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r"), nil
}
