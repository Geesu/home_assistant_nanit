package client

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loginServer answers like the Nanit API does to a login by hand: the
// first step gets an MFA token, the second one with the right code gets
// the tokens of a session.
func loginServer(t *testing.T) (*NanitClient, *[]map[string]string) {
	requests := &[]map[string]string{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fields := map[string]string{}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
		*requests = append(*requests, fields)

		assert.Equal(t, "/login", r.URL.Path)
		assert.Equal(t, "1", r.Header.Get("nanit-api-version"))

		switch {
		case fields["password"] != "right":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"bad credentials"}`))
		case fields["mfa_token"] == "":
			w.WriteHeader(482)
			w.Write([]byte(`{"mfa_token":"mfa-1","phone_suffix":"12","channel":"email"}`))
		case fields["mfa_token"] == "mfa-1" && fields["mfa_code"] == "0919":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"access_token":"access-1","refresh_token":"refresh-1"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"wrong code"}`))
		}
	}))
	t.Cleanup(server.Close)

	return &NanitClient{BaseURL: server.URL}, requests
}

func TestLoginInTwoSteps(t *testing.T) {
	client, requests := loginServer(t)

	first, err := client.Login("parent@example.com", "right", "", "")
	require.NoError(t, err)
	assert.False(t, first.Complete())
	assert.Equal(t, "mfa-1", first.MFAToken)

	second, err := client.Login("parent@example.com", "right", first.MFAToken, "0919")
	require.NoError(t, err)
	assert.True(t, second.Complete())
	assert.Equal(t, "access-1", second.AccessToken)
	assert.Equal(t, "refresh-1", second.RefreshToken)

	// The code is text: a zero at its start must arrive
	assert.Equal(t, "0919", (*requests)[1]["mfa_code"])
	assert.Equal(t, "email", (*requests)[0]["channel"])
}

func TestLoginWithAWrongPasswordIsRefused(t *testing.T) {
	client, _ := loginServer(t)

	answer, err := client.Login("parent@example.com", "wrong", "", "")

	assert.True(t, errors.Is(err, ErrLoginRefused))
	assert.False(t, answer.Complete())
	assert.Contains(t, err.Error(), "bad credentials")
}

func TestLoginWithAWrongCodeIsRefused(t *testing.T) {
	client, _ := loginServer(t)

	answer, err := client.Login("parent@example.com", "right", "mfa-1", "1111")

	assert.True(t, errors.Is(err, ErrLoginRefused))
	assert.False(t, answer.Complete())
}

func TestLoginThatTheServerLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)

	_, err := (&NanitClient{BaseURL: server.URL}).Login("parent@example.com", "right", "", "")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "429")
}
