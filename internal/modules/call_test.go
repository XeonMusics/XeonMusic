package modules

import "testing"

func TestBeginStreamEndIgnoresDuplicateCallback(t *testing.T) {
	const chatID int64 = 42
	streamEndInFlight.Delete(chatID)
	t.Cleanup(func() { streamEndInFlight.Delete(chatID) })

	if !beginStreamEnd(chatID) {
		t.Fatal("first stream-end callback was ignored")
	}
	if beginStreamEnd(chatID) {
		t.Fatal("duplicate stream-end callback was accepted")
	}
	finishStreamEnd(chatID)
	if !beginStreamEnd(chatID) {
		t.Fatal("stream-end callback was not accepted after prior callback finished")
	}
}
