package main

import (
	"bytes"
	cryptotls "crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
)

// Credentials of Cloudflare's TURN service. Nothing in here may print a user name, a credential or the key: errors name the
// step and the HTTP status only.

const turnKeys = "https://rtc.live.cloudflare.com/v1/turn/keys/"

type credential struct {
	Name                 string // what Cloudflare files the bytes under
	URLs                 []string
	Username, Credential string
	Issued               int64 // when the answer was in, ns on the clock of the bench
	Asked                int64 // when the question left
	Took                 Issue
}

// Issue is what one credential took to get, in ms.
type Issue struct {
	Name                  string
	DNS, TCP, TLS, Answer float64 // the first three are 0 on a connection that was open already
	Total                 float64
}

// issue asks for a credential that is good for ttl seconds. open keeps its connection, so a second call on it is a warm one.
func issue(open *http.Client, name string, ttl int) (c credential, err error) {
	body, _ := json.Marshal(map[string]any{"ttl": ttl, "customIdentifier": name})
	var dns, tcp, tls, sent, first int64
	stop := func(since *int64) { *since = nowNs() - *since }
	trace := &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { dns = nowNs() },
		DNSDone:              func(httptrace.DNSDoneInfo) { stop(&dns) },
		ConnectStart:         func(string, string) { tcp = nowNs() },
		ConnectDone:          func(string, string, error) { stop(&tcp) },
		TLSHandshakeStart:    func() { tls = nowNs() },
		TLSHandshakeDone:     func(cryptotls.ConnectionState, error) { stop(&tls) },
		WroteRequest:         func(httptrace.WroteRequestInfo) { sent = nowNs() },
		GotFirstResponseByte: func() { first = nowNs() },
	}
	c.Name, c.Asked = name, nowNs()
	var got struct{ IceServers []credential }
	err = ask(open, trace, "credentials/generate-ice-servers", body, &got)
	c.Issued = nowNs()
	if err != nil {
		return c, fmt.Errorf("issue %s: %w", name, err)
	}
	for _, s := range got.IceServers {
		if s.Username != "" {
			c.URLs, c.Username, c.Credential = s.URLs, s.Username, s.Credential
		}
	}
	ms := func(ns int64) float64 { return float64(ns) / 1e6 }
	c.Took = Issue{name, ms(dns), ms(tcp), ms(tls), ms(first - sent), ms(c.Issued - c.Asked)}
	return c, nil
}

func (c credential) revoke() error {
	if err := ask(http.DefaultClient, nil, "credentials/"+url.PathEscape(c.Username)+"/revoke", nil, nil); err != nil {
		return fmt.Errorf("revoke %s: %w", c.Name, err)
	}
	return nil
}

// lend is what tells the bench to use the credential for one side. round 2 is for the restart in the middle of a call.
func (c credential) lend(side string, round int) []string {
	own := fmt.Sprint("_", side, round, "=")
	return []string{"SOTTO_TURN_URLS" + own + strings.Join(c.URLs, ","), "SOTTO_TURN_USERNAME" + own + c.Username, "SOTTO_TURN_CREDENTIAL" + own + c.Credential}
}

func ask(open *http.Client, trace *httptrace.ClientTrace, path string, body []byte, into any) error {
	id, token := os.Getenv("SOTTO_TURN_KEY_ID"), os.Getenv("SOTTO_TURN_KEY_TOKEN")
	if id == "" || token == "" {
		return errors.New("SOTTO_TURN_KEY_ID or SOTTO_TURN_KEY_TOKEN is not set, see bench/README.md")
	}
	r, err := http.NewRequest("POST", turnKeys+id+"/"+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("the key does not fit into an address")
	}
	if trace != nil {
		r = r.WithContext(httptrace.WithClientTrace(r.Context(), trace))
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	a, err := open.Do(r)
	if err != nil {
		var u *url.Error // has the address in it, and that has the user name
		if errors.As(err, &u) {
			err = u.Err
		}
		return err
	}
	defer a.Body.Close()
	b, err := io.ReadAll(a.Body)
	if err != nil {
		return err
	}
	if a.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", a.StatusCode)
	}
	if into == nil {
		return nil
	}
	if json.Unmarshal(b, into) != nil {
		return errors.New("an answer in another shape")
	}
	return nil
}
