package userclient

import "testing"

func TestCallbackOnlyAnswersHaveDistinctObservableStates(t *testing.T) {
	empty := Object{"alert": false, "message": "", "url": ""}
	if observableAnswer(empty) {
		t.Fatal("empty acknowledgement is not proof of a terminal state")
	}
	if observableAnswer(Object{}) {
		t.Fatal("missing answer fields are not an observation")
	}
	a := Object{"alert": true, "message": "В этом разделе пока пусто.", "url": ""}
	b := Object{"alert": true, "message": "Different alert", "url": ""}
	if !observableAnswer(a) || callbackStateID(a) == callbackStateID(b) {
		t.Fatal("visible alerts lost")
	}
}
