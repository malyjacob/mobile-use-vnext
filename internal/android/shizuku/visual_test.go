package shizuku

import "testing"

func TestVisualRequest(t *testing.T) {
	const id = "12345678-1234-4123-8123-123456789abc"
	const command = "track=renderer&max=160&since=18446744073709551615&w=1080&h=2400&rot=0&until=99999"
	r := Request{Kind: KindVisualSample, TimeoutMS: 2000, AppInstance: id, CreateCommand: id, SFID: "18446744073709551615", Command: command}
	if err := validateRequest(r, nil); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Request){
		func(r *Request) { r.TimeoutMS++ }, func(r *Request) { r.TimeoutMS = 0 }, func(r *Request) { r.AppInstance = "" }, func(r *Request) { r.CreateCommand = "" },
		func(r *Request) { r.Command += "&until=1" }, func(r *Request) { r.Command = "track=auto" + command[len("track=renderer"):] },
		func(r *Request) { r.SFID += "0" }, func(r *Request) { r.Command = command + " " },
	} {
		bad := r
		mutate(&bad)
		if validateRequest(bad, nil) == nil {
			t.Fatal("accepted invalid request")
		}
	}
}

func TestVisualProbeRestricted(t *testing.T) {
	r := Request{Kind: KindCommand, Command: "dumpsys display", VisualUntil: 123, TimeoutMS: 2000, AppInstance: "12345678-1234-4123-8123-123456789abc"}
	if err := validateRequest(r, nil); err != nil {
		t.Fatal(err)
	}
	r.Command = "dumpsys SurfaceFlinger --display-id"
	if err := validateRequest(r, nil); err != nil {
		t.Fatal(err)
	}
	r.Command = "input keyevent BACK"
	if validateRequest(r, nil) == nil {
		t.Fatal("visual worker accepted input")
	}
}
