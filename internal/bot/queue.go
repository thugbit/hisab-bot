package bot

import "fmt"

// chatQueue is the FIFO of work waiting for one chat.
type chatQueue struct {
	fns []func()
}

// enqueue runs fn after everything already queued for the chat, on a worker
// goroutine that exists only while the chat has work. Updates of one chat are
// therefore strictly serial and in arrival order (a double-tapped button can
// never run twice at once), while different chats proceed in parallel.
func (b *Bot) enqueue(chatID int64, fn func()) {
	b.wg.Add(1)
	b.qmu.Lock()
	q := b.queues[chatID]
	if q != nil {
		q.fns = append(q.fns, fn)
		b.qmu.Unlock()
		return
	}
	q = &chatQueue{fns: []func(){fn}}
	b.queues[chatID] = q
	b.qmu.Unlock()
	go b.work(chatID, q)
}

// work drains one chat's queue and retires itself when it is empty.
func (b *Bot) work(chatID int64, q *chatQueue) {
	for {
		b.qmu.Lock()
		if len(q.fns) == 0 {
			delete(b.queues, chatID)
			b.qmu.Unlock()
			return
		}
		fn := q.fns[0]
		q.fns = q.fns[1:]
		b.qmu.Unlock()

		b.runSafely(fn)
		b.wg.Done()
	}
}

// runSafely keeps a panic in one handler from taking the process (or the
// chat's worker) down.
func (b *Bot) runSafely(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("panic while handling update", "panic", fmt.Sprint(r))
		}
	}()
	fn()
}

// wait blocks until every update accepted so far has been handled. Shutdown
// uses it to finish in-flight work; tests use it as a barrier.
func (b *Bot) wait() { b.wg.Wait() }
