package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"zypper/internal/audio"
	"zypper/internal/config"
	"zypper/internal/hotkey"
	"zypper/internal/indicator"
	"zypper/internal/postprocess"
	"zypper/internal/stt"
	"zypper/internal/typing"
)

type Service struct {
	cfg      config.Config
	recorder *audio.Recorder
	provider stt.Provider
	injector *typing.Injector
}

func NewService(cfg config.Config) (*Service, error) {
	provider, err := stt.New(cfg.Provider)
	if err != nil {
		return nil, err
	}

	return &Service{
		cfg:      cfg,
		recorder: audio.New(cfg.Recording),
		provider: provider,
		injector: typing.New(cfg.Output),
	}, nil
}

func (s *Service) RecordInteractive(ctx context.Context, input io.Reader, output io.Writer) error {
	reader := bufio.NewReader(input)

	fmt.Fprintln(output, "Press Enter to start recording.")
	if _, err := reader.ReadString('\n'); err != nil {
		return err
	}

	path, session, err := s.startRecording(ctx)
	if err != nil {
		return err
	}
	defer os.Remove(path)

	fmt.Fprintln(output, "Recording... press Enter to stop.")
	if _, err := reader.ReadString('\n'); err != nil {
		_ = session.Stop()
		_ = session.Wait(3 * time.Second)
		return err
	}

	return s.finishRecording(ctx, path, session, output)
}

func (s *Service) Watch(ctx context.Context, output io.Writer) error {
	watcher, err := hotkey.New(s.cfg.Hotkey.Key)
	if err != nil {
		return err
	}

	topBarIndicator, err := indicator.Start(ctx)
	if err != nil {
		fmt.Fprintf(output, "Warning: top bar indicator unavailable: %v\n", err)
	} else {
		defer topBarIndicator.Close()
		_ = topBarIndicator.SetRecording(false)
	}

	if s.cfg.Output.DryRun || strings.EqualFold(strings.TrimSpace(s.cfg.Output.Method), "none") {
		fmt.Fprintln(output, "Warning: output is configured for terminal-only mode (dry_run=true or method=none). Dictation will not be typed into apps.")
	}
	fmt.Fprintf(output, "Watching global hotkey %s (toggle). Press once to start recording, press again to transcribe and type at the active cursor. Ctrl+C to exit.\n", s.cfg.Hotkey.Key)
	events := make(chan struct{}, 32)
	postProcessQueue := make(chan string, 8)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case path := <-postProcessQueue:
				if strings.TrimSpace(path) == "" {
					continue
				}
				if err := s.transcribeAndType(ctx, path, output); err != nil {
					fmt.Fprintf(output, "dictation error: %v\n", err)
				}
				_ = os.Remove(path)
			}
		}
	}()

	watchErr := make(chan error, 1)
	go func() {
		watchErr <- watcher.Watch(ctx, events)
	}()

	var activePath string
	var activeSession *audio.Session

	for {
		select {
		case err := <-watchErr:
			if err != nil {
				return err
			}
			return nil
		case <-ctx.Done():
			if activeSession != nil {
				_ = activeSession.Stop()
				_ = activeSession.Wait(2 * time.Second)
				_ = os.Remove(activePath)
			}
			if topBarIndicator != nil {
				_ = topBarIndicator.SetRecording(false)
			}
			return nil
		case <-events:
			if activeSession == nil {
				path, session, err := s.startRecording(ctx)
				if err != nil {
					fmt.Fprintf(output, "start recording error: %v\n", err)
					continue
				}
				activePath = path
				activeSession = session
				if topBarIndicator != nil {
					_ = topBarIndicator.SetRecording(true)
				}
				fmt.Fprintln(output, "Recording...")
			} else {
				if err := activeSession.Stop(); err != nil {
					fmt.Fprintf(output, "stop recording error: %v\n", err)
					if topBarIndicator != nil {
						_ = topBarIndicator.SetRecording(false)
					}
					_ = os.Remove(activePath)
					activePath = ""
					activeSession = nil
					continue
				}
				if err := activeSession.Wait(3 * time.Second); err != nil {
					fmt.Fprintf(output, "recording finalize error: %v\n", err)
					if topBarIndicator != nil {
						_ = topBarIndicator.SetRecording(false)
					}
					_ = os.Remove(activePath)
					activePath = ""
					activeSession = nil
					continue
				}
				if topBarIndicator != nil {
					_ = topBarIndicator.SetRecording(false)
				}
				select {
				case postProcessQueue <- activePath:
					fmt.Fprintln(output, "Processing...")
				default:
					fmt.Fprintln(output, "dictation queue is full; dropping recording")
					_ = os.Remove(activePath)
				}
				activePath = ""
				activeSession = nil
			}
		}
	}
}

func (s *Service) startRecording(ctx context.Context) (string, *audio.Session, error) {
	path, err := s.recorder.NewTempPath()
	if err != nil {
		return "", nil, err
	}
	session, err := s.recorder.Start(ctx, path)
	if err != nil {
		return "", nil, err
	}
	return path, session, nil
}

func (s *Service) finishRecording(ctx context.Context, path string, session *audio.Session, output io.Writer) error {
	if err := session.Stop(); err != nil {
		return err
	}
	if err := session.Wait(3 * time.Second); err != nil {
		return err
	}

	return s.transcribeAndType(ctx, path, output)
}

func (s *Service) transcribeAndType(ctx context.Context, path string, output io.Writer) error {
	text, err := s.provider.Transcribe(ctx, path)
	if err != nil {
		return err
	}
	text = postprocess.Apply(text, s.cfg.Provider.Language)
	if text == "" {
		return fmt.Errorf("empty transcript")
	}

	if err := s.injector.Type(text); err != nil {
		return err
	}
	if s.cfg.Debug {
		fmt.Fprintf(output, "Dictated: %s\n", text)
	}
	return nil
}
