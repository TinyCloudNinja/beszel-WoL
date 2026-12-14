//go:build testing

package hub_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	beszelTests "github.com/henrygd/beszel/internal/tests"
	"github.com/stretchr/testify/require"
)

func wolRequest(t *testing.T, handler http.Handler, method, path, token, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder.Result()
}

func TestWolSendEndpoint(t *testing.T) {
	hub, handler := firstUserTestMux(t)
	t.Cleanup(hub.Cleanup)
	owner, err := beszelTests.CreateUserWithRole(hub, "owner@example.com", "password123", "user")
	require.NoError(t, err)
	other, err := beszelTests.CreateUserWithRole(hub, "other@example.com", "password123", "user")
	require.NoError(t, err)
	readonly, err := beszelTests.CreateUserWithRole(hub, "readonly@example.com", "password123", "readonly")
	require.NoError(t, err)
	ownerToken, err := owner.NewAuthToken()
	require.NoError(t, err)
	otherToken, err := other.NewAuthToken()
	require.NoError(t, err)
	readonlyToken, err := readonly.NewAuthToken()
	require.NoError(t, err)

	withMac, err := beszelTests.CreateRecord(hub, "systems", map[string]any{
		"name": "pc", "host": "127.0.0.1", "port": "45876", "status": "paused", "users": []string{owner.Id},
		"wolMac": "AA:BB:CC:DD:EE:FF", "wolBroadcast": "127.0.0.1",
	})
	require.NoError(t, err)
	withoutMac, err := beszelTests.CreateRecord(hub, "systems", map[string]any{
		"name": "nomac", "host": "127.0.0.1", "port": "45876", "status": "paused", "users": []string{owner.Id},
	})
	require.NoError(t, err)

	send := func(token, systemID string) *http.Response {
		return wolRequest(t, handler, http.MethodPost, "/api/beszel/wol", token, `{"system":"`+systemID+`"}`)
	}

	t.Run("owner sends magic packet", func(t *testing.T) {
		response := send(ownerToken, withMac.Id)
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode, string(body))
		require.JSONEq(t, `{"mac":"AA:BB:CC:DD:EE:FF"}`, string(body))
		record, err := hub.FindRecordById("systems", withMac.Id)
		require.NoError(t, err)
		require.False(t, record.GetDateTime("wolLastRun").IsZero())
	})

	t.Run("other user cannot wake system", func(t *testing.T) {
		response := send(otherToken, withMac.Id)
		defer response.Body.Close()
		require.Equal(t, http.StatusNotFound, response.StatusCode)
	})

	t.Run("unauthenticated request is rejected", func(t *testing.T) {
		response := send("", withMac.Id)
		defer response.Body.Close()
		require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	})

	t.Run("readonly user cannot wake system", func(t *testing.T) {
		response := send(readonlyToken, withMac.Id)
		defer response.Body.Close()
		require.Equal(t, http.StatusForbidden, response.StatusCode)
	})

	t.Run("system without MAC is rejected", func(t *testing.T) {
		response := send(ownerToken, withoutMac.Id)
		defer response.Body.Close()
		require.Equal(t, http.StatusBadRequest, response.StatusCode)
	})
}

func TestWolSystemValidationOnUpdate(t *testing.T) {
	hub, handler := firstUserTestMux(t)
	t.Cleanup(hub.Cleanup)
	owner, err := beszelTests.CreateUserWithRole(hub, "owner@example.com", "password123", "user")
	require.NoError(t, err)
	token, err := owner.NewAuthToken()
	require.NoError(t, err)
	system, err := beszelTests.CreateRecord(hub, "systems", map[string]any{
		"name": "pc", "host": "127.0.0.1", "port": "45876", "status": "paused", "users": []string{owner.Id},
	})
	require.NoError(t, err)

	patch := func(data map[string]any) *http.Response {
		body, err := json.Marshal(data)
		require.NoError(t, err)
		return wolRequest(t, handler, http.MethodPatch, "/api/collections/systems/records/"+system.Id, token, string(body))
	}
	expectStatus := func(data map[string]any, status int) string {
		response := patch(data)
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, status, response.StatusCode, string(body))
		return string(body)
	}

	expectStatus(map[string]any{"wolMac": "not-a-mac"}, http.StatusBadRequest)
	expectStatus(map[string]any{"wolMac": "AA:BB:CC:DD:EE:FF", "wolBroadcast": "fe80::1"}, http.StatusBadRequest)
	expectStatus(map[string]any{"wolMac": "", "wolSchedule": map[string]any{"enabled": true, "time": "07:30", "days": []int{1}, "tz": "UTC"}}, http.StatusBadRequest)

	body := expectStatus(map[string]any{"wolMac": "aa-bb-cc-dd-ee-0f", "wolBroadcast": "192.168.1.255"}, http.StatusOK)
	require.Contains(t, body, `"wolMac":"AA:BB:CC:DD:EE:0F"`)
	require.Contains(t, body, `"wolBroadcast":"192.168.1.255"`)

	expectStatus(map[string]any{"wolSchedule": map[string]any{"enabled": true, "time": "7:30", "days": []int{1}, "tz": "UTC"}}, http.StatusBadRequest)
	expectStatus(map[string]any{"wolSchedule": map[string]any{"enabled": true, "time": "07:30", "days": []int{1, 5}, "tz": "Europe/Berlin"}}, http.StatusOK)

	// unrelated edits must not discard the stored schedule
	body = expectStatus(map[string]any{"name": "renamed"}, http.StatusOK)
	require.Contains(t, body, `"time":"07:30"`)
	require.Contains(t, body, `"tz":"Europe/Berlin"`)
}
