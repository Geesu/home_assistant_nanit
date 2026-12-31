package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/client"
	"github.com/indiefan/home_assistant_nanit/pkg/session"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog"
	"golang.org/x/term"
)

// runLogin is the command "login": it asks for the e-mail address, the
// password and the code that Nanit sends, and stores the session that the
// program runs with from then on. It returns the exit code.
//
// It takes the place of scripts/init-nanit.sh, which needed bash, curl
// and jq and saved a session that did not work when the code was typed
// in another form than it expected.
func runLogin() int {
	// Only what goes wrong is logged here: the output belongs to the command
	initLogger()
	zerolog.SetGlobalLevel(zerolog.WarnLevel)
	utils.LoadDotEnvFile()

	sessionFile := utils.EnvVarStr("NANIT_SESSION_FILE", "/data/session.json")
	input := bufio.NewReader(os.Stdin)

	email, err := ask(input, "Nanit email: ")
	if err != nil || email == "" {
		fmt.Fprintln(os.Stderr, "No email address was given.")
		return 1
	}

	password, err := askSecret(input, "Nanit password: ")
	if err != nil || password == "" {
		fmt.Fprintln(os.Stderr, "No password was given.")
		return 1
	}

	api := &client.NanitClient{}

	answer, err := api.Login(email, password, "", "")
	if err != nil {
		return loginFailed(err, "Check the email address and the password.")
	}

	if !answer.Complete() {
		code, err := ask(input, "Code that Nanit has sent to your email, for example 0123: ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "No code was given.")
			return 1
		}

		// The code is text, so a zero at its start is kept. Quotes
		// around it, which the script used to need, are accepted.
		code = strings.Map(func(r rune) rune {
			if r == '"' || r == '\'' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, code)

		if code == "" {
			fmt.Fprintln(os.Stderr, "No code was given.")
			return 1
		}

		answer, err = api.Login(email, password, answer.MFAToken, code)
		if err != nil {
			return loginFailed(err, "Check the code and run this again for a new one.")
		}

		if !answer.Complete() {
			fmt.Fprintln(os.Stderr, "Nanit has asked for another code. Run this again.")
			return 1
		}
	}

	if answer.RefreshToken == "" {
		fmt.Fprintln(os.Stderr, "Nanit has accepted the login, but sent no refresh token, so the session would not last. Nothing was saved.")
		return 1
	}

	store := session.InitSessionStore(sessionFile)

	saveErr := store.Update(func(s *session.Session) {
		s.Revision = session.Revision
		s.RefreshToken = answer.RefreshToken
		s.AuthToken = answer.AccessToken
		s.AuthTime = time.Time{}

		if answer.AccessToken != "" {
			s.AuthTime = time.Now()
		}

		// The list of cameras belongs to the account that was logged
		// in before. It is fetched again at the next start.
		s.Babies = nil
	})

	if saveErr != nil {
		fmt.Fprintf(os.Stderr, "The session could not be saved to %v: %v\n", sessionFile, saveErr)
		return 1
	}

	fmt.Printf("Logged in. Session saved to %v\n", sessionFile)

	return 0
}

func loginFailed(err error, hint string) int {
	fmt.Fprintf(os.Stderr, "\nThe login did not work, so no session was saved: %v\n", err)

	if errors.Is(err, client.ErrLoginRefused) {
		fmt.Fprintln(os.Stderr, hint)
	}

	return 1
}

func ask(input *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)

	line, err := input.ReadString('\n')
	line = strings.TrimSpace(line)

	if line != "" {
		return line, nil
	}

	return "", err
}

// askSecret reads a line without showing it. Without a terminal, as with
// input from a pipe, it reads the line as it comes.
func askSecret(input *bufio.Reader, prompt string) (string, error) {
	fd := int(os.Stdin.Fd())

	if !term.IsTerminal(fd) {
		return ask(input, prompt)
	}

	fmt.Print(prompt)
	secret, err := term.ReadPassword(fd)
	fmt.Println()

	return strings.TrimRight(string(secret), "\r\n"), err
}
