package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"zypper/internal/config"
)

type Recorder struct {
	cfg config.RecordingConfig
}

type Session struct {
	cmd     *exec.Cmd
	errOut  *bytes.Buffer
	done    chan error
	stopMu  sync.Mutex
	stopped bool
}

func New(cfg config.RecordingConfig) *Recorder {
	return &Recorder{cfg: cfg}
}

func (r *Recorder) NewTempPath() (string, error) {
	dir := r.cfg.TempDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, fmt.Sprintf("zypper-%d.wav", time.Now().UnixNano())), nil
}

func (r *Recorder) Start(ctx context.Context, path string) (*Session, error) {
	args := []string{
		"--file-format=wav",
		fmt.Sprintf("--rate=%d", r.cfg.SampleRate),
		fmt.Sprintf("--channels=%d", r.cfg.Channels),
	}
	if r.cfg.Device != "" {
		args = append(args, fmt.Sprintf("--device=%s", r.cfg.Device))
	}
	args = append(args, path)

	cmd := exec.CommandContext(ctx, "parecord", args...)
	errOut := &bytes.Buffer{}
	cmd.Stderr = errOut

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	s := &Session{
		cmd:    cmd,
		errOut: errOut,
		done:   make(chan error, 1),
	}

	go func() {
		err := cmd.Wait()
		if err != nil {
			s.done <- fmt.Errorf("parecord failed: %w (%s)", err, errOut.String())
			return
		}
		s.done <- nil
	}()

	return s, nil
}

func (s *Session) Stop() error {
	s.stopMu.Lock()
	if s.stopped {
		s.stopMu.Unlock()
		return nil
	}
	s.stopped = true
	s.stopMu.Unlock()

	if s.cmd.Process == nil {
		return nil
	}

	if err := s.cmd.Process.Signal(os.Interrupt); err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return err
	}
	return nil
}

func (s *Session) Wait(timeout time.Duration) error {
	if timeout <= 0 {
		return <-s.done
	}

	select {
	case err := <-s.done:
		return err
	case <-time.After(timeout):
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		err := <-s.done
		if err != nil {
			return err
		}
		return errors.New("recording timed out during shutdown")
	}
}
