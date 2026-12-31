package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// LoginAnswer - what the server has answered to one step of a login
type LoginAnswer struct {
	// MFAToken - set when the server has sent a code to the owner of
	// the account and waits for it. It goes into the second step.
	MFAToken string

	// AccessToken and RefreshToken - set when the login is complete
	AccessToken  string
	RefreshToken string
}

// Complete reports whether the login has led to a session
func (answer LoginAnswer) Complete() bool {
	return answer.RefreshToken != "" || answer.AccessToken != ""
}

// ErrLoginRefused - the server has not accepted the e-mail address, the
// password or the code
var ErrLoginRefused = errors.New("the server has not accepted the login")

type loginResponsePayload struct {
	MFAToken     string `json:"mfa_token,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

// Login sends one step of a login by hand. The first step carries the
// e-mail address and the password. For an account with a second factor
// the server answers with an MFA token and sends a code by e-mail, and
// the second step repeats the first with that token and the code.
//
// It is for the login command. During a run, the program authorizes
// itself with the session that this login has made.
func (c *NanitClient) Login(email string, password string, mfaToken string, mfaCode string) (LoginAnswer, error) {
	fields := map[string]string{
		"email":    email,
		"password": password,
		"channel":  "email",
	}

	if mfaToken != "" {
		fields["mfa_token"] = mfaToken
		fields["mfa_code"] = mfaCode
	}

	body, err := json.Marshal(fields)
	if err != nil {
		return LoginAnswer{}, fmt.Errorf("unable to prepare the login: %w", err)
	}

	req, err := http.NewRequest("POST", c.url("/login"), bytes.NewBuffer(body))
	if err != nil {
		return LoginAnswer{}, fmt.Errorf("unable to prepare the login: %w", err)
	}

	req.Header.Add("Content-Type", "application/json")
	req.Header.Add("nanit-api-version", "1") // without it the server refuses an account with a second factor

	res, err := myClient.Do(req)
	if err != nil {
		return LoginAnswer{}, fmt.Errorf("the Nanit server could not be reached: %w", err)
	}

	defer res.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))

	// The server answers the first step of an account with a second
	// factor with a status of its own (482), and a refusal with a body
	// too. So the body counts first, and the status after it.
	payload := loginResponsePayload{}
	json.Unmarshal(raw, &payload)

	answer := LoginAnswer{MFAToken: payload.MFAToken, AccessToken: payload.AccessToken, RefreshToken: payload.RefreshToken}

	if answer.Complete() || answer.MFAToken != "" {
		return answer, nil
	}

	switch res.StatusCode {
	case http.StatusTooManyRequests:
		return answer, errors.New("the Nanit server asks for fewer requests (429). Wait for a while, an hour is safe, and try again")
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return answer, fmt.Errorf("%w (status %v)%v", ErrLoginRefused, res.StatusCode, serverMessage(raw))
	}

	return answer, fmt.Errorf("the Nanit server gave an answer that this program does not understand (status %v)%v", res.StatusCode, serverMessage(raw))
}

// serverMessage - what a refusal of the server says, cut to a line, for
// showing it to the person who logs in. Such an answer holds no token.
func serverMessage(raw []byte) string {
	text := strings.Join(strings.Fields(string(raw)), " ")

	if text == "" {
		return ""
	}

	if len(text) > 300 {
		text = text[:300] + "..."
	}

	return ": " + text
}
