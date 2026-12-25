package engine

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Notify saves one Agent message for the control App message center. The
// control sync is the delivery channel, so notification.state is queued
// (saved and queued) rather than a claim that the user saw it. executed still
// means only "the message was saved".
func (e *Engine) Notify(agent, p string, req *protocol.NotifyRequest) (*protocol.Result, *protocol.APIError) {
	return e.NotifyCtx(context.Background(), agent, p, req)
}

// NotifyCtx is Notify carrying request trace metadata.
func (e *Engine) NotifyCtx(ctx context.Context, agent, p string, req *protocol.NotifyRequest) (*protocol.Result, *protocol.APIError) {
	op, duplicate, apiErr := e.registerDetachedOperationCtx(ctx, p, agent, "notify")
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		// The message is saved by the first accepted call only.
		return duplicate, nil
	}
	if req == nil || strings.TrimSpace(req.Title) == "" {
		return e.finishWithError(op, "admission", protocol.Invalid("notify 的 title 不能为空或全空白")), nil
	}
	if utf8.RuneCountInString(req.Title) > protocol.MaxNotifyTitleRunes {
		return e.finishWithError(op, "admission",
			protocol.Invalid("title 超过长度上限").WithDetail("limit", protocol.MaxNotifyTitleRunes)), nil
	}
	if strings.TrimSpace(req.Message) == "" {
		return e.finishWithError(op, "admission", protocol.Invalid("notify 的 message 不能为空或全空白")), nil
	}
	if utf8.RuneCountInString(req.Message) > protocol.MaxTextRunes {
		return e.finishWithError(op, "admission",
			protocol.Invalid("message 超过长度上限").WithDetail("limit", protocol.MaxTextRunes)), nil
	}
	messageID, count, totalBytes := e.storeMessage(req.Title, req.Message, time.Now())
	e.persistMessages()
	saved := true
	result := &protocol.Result{
		OperationID: op.ID,
		Outcome:     OutcomeExecuted,
		MessageID:   messageID,
		Saved:       &saved,
		Notification: &protocol.NotificationView{
			State: "queued",
		},
	}
	e.finishOperation(op, OutcomeExecuted, "saved", nil)
	if e.log != nil {
		// Only bounded counts are logged; title and message never are.
		e.log.EventCtx(ctx, eventlog.Info, "notify.saved",
			eventlog.Str("operation_id", op.ID),
			eventlog.Int("count", count), eventlog.Int("bytes", totalBytes))
	}
	return result, nil
}
