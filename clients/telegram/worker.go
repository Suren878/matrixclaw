package telegram

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/Suren878/matrixclaw/internal/safego"
)

func (w *Worker) Run(ctx context.Context) error {
	if !w.config.SkipCommandRegistration {
		w.registerCommands(ctx)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, 2)
	w.runLoopSafely("telegram.updateLoop", errc, func() error { return w.runUpdateLoop(runCtx) })
	w.runLoopSafely("telegram.deliveryLoop", errc, func() error { return w.runDeliveryLoop(runCtx) })
	err := <-errc
	cancel()
	<-errc
	if err == nil || ctx.Err() != nil {
		return nil
	}
	return err
}

func (w *Worker) runLoopSafely(name string, errc chan<- error, run func() error) {
	safego.Go(name, func() {
		var err error
		if !safego.Run(name+".body", func() {
			err = run()
		}) {
			err = errors.New(name + " panicked")
		}
		errc <- err
	})
}

func (w *Worker) runUpdateLoop(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if err := w.pollOnce(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if IsRetryable(err) {
				wait := pollRetryDelay
				var apiErr *APIError
				if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
					wait = apiErr.RetryAfter
				}
				if !sleepContext(ctx, wait) {
					return nil
				}
				continue
			}
			return err
		}
	}
}

func (w *Worker) runDeliveryLoop(ctx context.Context) error {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		if err := w.deliverPending(ctx); err != nil && ctx.Err() == nil {
			log.Printf("telegram: delivery failed: %v", err)
		}
		timer.Reset(streamFlushInterval)
	}
}

func (w *Worker) pollOnce(ctx context.Context) error {
	updates, err := w.api.GetUpdates(ctx, GetUpdatesRequest{
		Offset:         w.offset.Load(),
		Limit:          pollLimit,
		TimeoutSeconds: int(pollTimeout / time.Second),
		AllowedUpdates: telegramAllowedUpdates(),
	})
	if err != nil {
		return err
	}
	updates = w.withRestOfAlbum(ctx, updates)
	handled := make([]bool, len(updates))
	for i, update := range updates {
		w.offset.Store(max(w.offset.Load(), update.UpdateID+1))
		if handled[i] {
			continue
		}
		var err error
		if album := albumAt(updates, i); len(album) > 1 {
			messages := make([]*Message, 0, len(album))
			for _, j := range album {
				handled[j] = true
				messages = append(messages, updates[j].Message)
			}
			err = w.handleAlbum(ctx, messages)
		} else {
			err = w.handleUpdate(ctx, update)
		}
		if err != nil {
			log.Printf("telegram: update %d failed: %v", update.UpdateID, err)
			_ = w.sendTextForUpdate(ctx, update, "Internal error while processing the request.")
		}
	}
	return nil
}

// albumPollTimeout is how long to wait for the rest of an album whose first
// messages ended a batch.
const albumPollTimeout = time.Second

// withRestOfAlbum adds the updates still coming when the batch ends with
// part of an album, so the album is handled as one message.
func (w *Worker) withRestOfAlbum(ctx context.Context, updates []Update) []Update {
	for range 3 {
		if len(updates) == 0 || updates[len(updates)-1].Message == nil || updates[len(updates)-1].Message.MediaGroupID == "" {
			return updates
		}
		more, err := w.api.GetUpdates(ctx, GetUpdatesRequest{
			Offset:         updates[len(updates)-1].UpdateID + 1,
			Limit:          pollLimit,
			TimeoutSeconds: int(albumPollTimeout / time.Second),
			AllowedUpdates: telegramAllowedUpdates(),
		})
		if err != nil || len(more) == 0 {
			return updates
		}
		updates = append(updates, more...)
	}
	return updates
}

// albumAt is the indexes of the updates from i on that carry the album of
// the message at i, in order; nothing when it is no album.
func albumAt(updates []Update, i int) []int {
	first := updates[i].Message
	if first == nil || first.MediaGroupID == "" {
		return nil
	}
	var album []int
	for j := i; j < len(updates); j++ {
		if m := updates[j].Message; m != nil && m.MediaGroupID == first.MediaGroupID && m.Chat.ID == first.Chat.ID {
			album = append(album, j)
		}
	}
	return album
}

func (w *Worker) handleUpdate(ctx context.Context, update Update) error {
	if update.CallbackQuery != nil {
		return w.handleCallbackQuery(ctx, update.CallbackQuery)
	}
	if update.InlineQuery != nil {
		return w.handleInlineQuery(ctx, update.InlineQuery)
	}
	if update.ChosenInlineResult != nil {
		return w.handleChosenInlineResult(ctx, update.ChosenInlineResult)
	}
	if update.GuestMessage != nil {
		return w.handleTextMessage(ctx, update.GuestMessage)
	}
	return w.handleTextMessage(ctx, update.Message)
}

func telegramAllowedUpdates() []string {
	return []string{"message", "guest_message", "inline_query", "chosen_inline_result", "callback_query"}
}
