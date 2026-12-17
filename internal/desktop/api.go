package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/jacklocke/netrunner/internal/server"
	"github.com/jacklocke/netrunner/internal/sysproc"
)

// apiClient parla con le API locali di NetRunner, presentando il token
// nell'header come fa la seconda istanza. Così "Connetti" e "Copia comando"
// seguono esattamente la stessa strada dell'interfaccia web (validazione,
// caricamento della chiave in ssh-agent, errori con suggerimento).
type apiClient struct {
	base, token string
	hc          *http.Client
}

// apiError è un errore restituito dalle API, con l'eventuale suggerimento.
type apiError struct {
	Code    string `json:"code"`
	Message string `json:"error"`
	Hint    string `json:"hint"`
}

func (e *apiError) Error() string { return e.Message }

func (c *apiClient) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set(server.TokenHeader, c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("servizio locale non raggiungibile: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		ae := &apiError{}
		if json.Unmarshal(data, ae) != nil || ae.Message == "" {
			ae.Message = fmt.Sprintf("errore %d", resp.StatusCode)
		}
		return ae
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func newAPIClient(base, token string) *apiClient {
	return &apiClient{base: base, token: token, hc: &http.Client{Timeout: 30 * time.Second}}
}

// connect lancia il client del server; restituisce il nome del launcher usato.
func (c *apiClient) connect(id string) (string, error) {
	var out struct {
		Launcher string `json:"launcher"`
	}
	err := c.do(http.MethodPost, "/api/servers/"+url.PathEscape(id)+"/connect", nil, &out)
	return out.Launcher, err
}

// command restituisce la riga di comando del launcher e la variante ssh.
func (c *apiClient) command(id string) (cmd, sshCmd string, err error) {
	var out struct {
		Command    string `json:"command"`
		SSHCommand string `json:"sshCommand"`
		Error      string `json:"error"`
	}
	if err := c.do(http.MethodGet, "/api/servers/"+url.PathEscape(id)+"/command", nil, &out); err != nil {
		return "", "", err
	}
	if out.Command == "" && out.Error != "" {
		return "", out.SSHCommand, errors.New(out.Error)
	}
	return out.Command, out.SSHCommand, nil
}

// copyToClipboard copia il testo negli appunti con lo strumento del sistema,
// passandolo sullo standard input (mai come argomento, mai tramite shell).
func copyToClipboard(s string) error {
	var cmds [][]string
	switch runtime.GOOS {
	case "darwin":
		cmds = [][]string{{"pbcopy"}}
	case "windows":
		cmds = [][]string{{"clip.exe"}}
	default:
		cmds = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, c := range cmds {
		p, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(p, c[1:]...)
		cmd.Stdin = strings.NewReader(s)
		cmd.SysProcAttr = sysproc.Hidden() // niente lampo di console per clip.exe
		return cmd.Run()
	}
	return errors.New("nessuno strumento per gli appunti trovato")
}
