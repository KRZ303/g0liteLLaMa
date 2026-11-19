package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"time"

	"g0litellama/internal/account"
)

const runtimeAccountUsername = "runtime-smoke"

func createRuntimeAccount(root string) (*account.Store, string, error) {
	store := account.NewStore(root)
	password := rand.Text()
	if err := store.Create(runtimeAccountUsername, password); err != nil {
		return nil, "", fmt.Errorf("create runtime smoke account: %w", err)
	}
	return store, password, nil
}

func loginRuntimeAccount(ctx context.Context, origin, password string, timeout time.Duration) (*http.Client, error) {
	body, _ := json.Marshal(map[string]string{"username": runtimeAccountUsername, "password": password})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/g0litellama/v1/account/login", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: timeout}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return nil, fmt.Errorf("runtime smoke login returned HTTP %d", response.StatusCode)
	}
	if len(jar.Cookies(request.URL)) == 0 {
		return nil, errors.New("runtime smoke login returned no session cookie")
	}
	return client, nil
}
