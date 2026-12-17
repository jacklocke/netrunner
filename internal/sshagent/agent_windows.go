//go:build windows

package sshagent

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	pipePath    = `\\.\pipe\openssh-ssh-agent`
	serviceName = "ssh-agent"
	// EnableFlag è l'opzione con cui NetRunner rilancia se stesso, elevato,
	// per attivare il servizio (vedi EnableService).
	EnableFlag = "enable-ssh-agent"
)

// ErrCancelled: l'utente ha rifiutato la richiesta UAC.
var ErrCancelled = errors.New("richiesta di amministratore annullata")

func dial() (io.ReadWriteCloser, error) {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" && sock != pipePath {
		if f, err := openPipe(sock); err == nil {
			return f, nil
		}
	}
	return openPipe(pipePath)
}

// openPipe apre la named pipe in modalità asincrona (overlapped). Il client
// agent di x/crypto legge e scrive in parallelo: con un handle sincrono la
// lettura in attesa bloccherebbe ogni scrittura e la richiesta non finirebbe mai.
func openPipe(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// openService apre il servizio con soli diritti di lettura (nessun admin).
func openService() (*mgr.Service, func(), error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, nil, err
	}
	name, _ := windows.UTF16PtrFromString(serviceName)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		windows.CloseServiceHandle(m)
		return nil, nil, err
	}
	return &mgr.Service{Name: serviceName, Handle: h}, func() {
		windows.CloseServiceHandle(h)
		windows.CloseServiceHandle(m)
	}, nil
}

func serviceStatus(st *Status) {
	s, closeFn, err := openService()
	if err != nil {
		st.Service = "missing"
		st.Hint = "Il servizio ssh-agent non è installato: aggiungi la funzionalità facoltativa \"Client OpenSSH\" di Windows."
		return
	}
	defer closeFn()
	if q, err := s.Query(); err == nil {
		switch q.State {
		case svc.Running:
			st.Service = "running"
		case svc.Stopped:
			st.Service = "stopped"
		default:
			st.Service = "pending"
		}
	}
	if c, err := s.Config(); err == nil {
		switch c.StartType {
		case mgr.StartAutomatic:
			st.StartType = "automatic"
		case mgr.StartManual:
			st.StartType = "manual"
		case mgr.StartDisabled:
			st.StartType = "disabled"
		}
	}
	st.CanEnable = st.Service != "running" || st.StartType != "automatic"
	if st.CanEnable {
		st.Hint = "NetRunner può attivare ssh-agent (avvio automatico): Windows chiederà la conferma dell'amministratore."
	}
}

// RequestEnable rilancia NetRunner come amministratore (richiesta UAC) per
// attivare il servizio, poi aspetta che sia in esecuzione.
func RequestEnable(timeout time.Duration) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	args, _ := windows.UTF16PtrFromString("-" + EnableFlag)
	if err := windows.ShellExecute(0, verb, file, args, nil, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrCancelled
		}
		return fmt.Errorf("avvio come amministratore: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if c, err := dial(); err == nil {
			c.Close()
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("ssh-agent non risulta attivo dopo la richiesta: controlla il servizio in services.msc")
}

// EnableService imposta ssh-agent ad avvio automatico e lo avvia. Va eseguito
// come amministratore (è ciò che fa il processo lanciato da RequestEnable).
func EnableService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return err
	}
	if c.StartType != mgr.StartAutomatic {
		c.StartType = mgr.StartAutomatic
		if err := s.UpdateConfig(c); err != nil {
			return err
		}
	}
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	for i := 0; i < 50; i++ {
		if q, err := s.Query(); err == nil && q.State == svc.Running {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("il servizio non è partito")
}
