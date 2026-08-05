package hostsession

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	defaultInitialReconnectDelay = time.Second
	defaultMaximumReconnectDelay = 30 * time.Second
)

type Runner struct {
	Client                Client
	Hello                 protocol.HostHello
	Logger                *slog.Logger
	InitialReconnectDelay time.Duration
	MaximumReconnectDelay time.Duration
	Reconciler            Reconciler
	PollInterval          time.Duration
}

type Reconciler interface {
	Reconcile(context.Context, protocol.DesiredState) (protocol.ObservedSnapshot, error)
}

func (runner Runner) Run(ctx context.Context) error {
	if err := validateClient(runner.Client); err != nil {
		return fmt.Errorf("validate Host session client: %w", err)
	}
	if err := validateHostHello(runner.Hello); err != nil {
		return fmt.Errorf("validate HostHello: %w", err)
	}
	initialDelay := runner.InitialReconnectDelay
	if initialDelay == 0 {
		initialDelay = defaultInitialReconnectDelay
	}
	maximumDelay := runner.MaximumReconnectDelay
	if maximumDelay == 0 {
		maximumDelay = defaultMaximumReconnectDelay
	}
	if initialDelay < 0 || maximumDelay < initialDelay {
		return errors.New("Host session reconnect delays are invalid")
	}
	logger := runner.Logger
	if logger == nil {
		logger = slog.Default()
	}

	delay := initialDelay
	for {
		session, err := runner.Client.Connect(ctx, runner.Hello)
		if err == nil {
			logger.InfoContext(ctx, "authenticated Controller session connected",
				"controllerNodeId", session.ControllerHello.ControllerNodeID,
				"incarnationId", session.ControllerHello.IncarnationID,
			)
			delay = initialDelay
			if runner.Reconciler == nil {
				err = session.Wait(ctx)
			} else {
				err = runner.synchronize(ctx, session)
			}
			_ = session.Close()
		}
		if ctx.Err() != nil {
			return nil
		}
		logger.WarnContext(ctx, "Controller session unavailable; reconnecting",
			"error", err,
			"retryDelay", delay,
		)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-timer.C:
		}
		if delay < maximumDelay {
			delay *= 2
			if delay > maximumDelay {
				delay = maximumDelay
			}
		}
	}
}

func (runner Runner) synchronize(ctx context.Context, session *Session) error {
	pollInterval := runner.PollInterval
	if pollInterval == 0 {
		pollInterval = time.Second
	}
	if pollInterval < 0 {
		return errors.New("Host desired-state poll interval is invalid")
	}
	for {
		desired, err := session.ReadDesired(ctx)
		if err != nil {
			return err
		}
		observed, err := runner.Reconciler.Reconcile(ctx, desired)
		if err != nil {
			return fmt.Errorf("reconcile Controller desired state: %w", err)
		}
		if err := session.WriteObserved(ctx, observed); err != nil {
			return err
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}
