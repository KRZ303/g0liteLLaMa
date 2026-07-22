package server

import (
	"context"
	"sync"
)

func (s *Server) startStatusSubscription(ctx context.Context, writer *wsWriter) func() {
	if s.statusEvents == nil {
		return nil
	}

	ch, unsubscribe := s.statusEvents.Subscribe()
	stop := make(chan struct{})
	var once sync.Once
	stopSubscription := func() {
		once.Do(func() {
			close(stop)
			unsubscribe()
		})
	}
	go func() {
		defer recoverServerGoroutine("status subscription", nil)
		defer stopSubscription()
		for {
			select {
			case _, ok := <-ch:
				if !ok {
					return
				}
				if err := writer.sendStatus(s.statusResponse(ctx)); err != nil {
					stopSubscription()
					return
				}
			case <-stop:
				return
			}
		}
	}()

	return func() {
		stopSubscription()
	}
}

func (s *Server) startLogSubscription(writer *wsWriter) func() {
	snapshot, ch, unsubscribe := s.logs.Subscribe()
	for _, entry := range snapshot {
		if err := writer.sendLog(entry); err != nil {
			unsubscribe()
			return func() {}
		}
	}

	stop := make(chan struct{})
	var once sync.Once
	stopSubscription := func() {
		once.Do(func() {
			close(stop)
			unsubscribe()
		})
	}
	go func() {
		defer recoverServerGoroutine("log subscription", nil)
		defer stopSubscription()
		for {
			select {
			case entry, ok := <-ch:
				if !ok {
					return
				}
				if err := writer.sendLog(entry); err != nil {
					stopSubscription()
					return
				}
			case <-stop:
				return
			}
		}
	}()

	return func() {
		stopSubscription()
	}
}
