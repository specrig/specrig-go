package flows

import (
	"fmt"
	"slices"
	"strings"

	"github.com/specrig/specrig-go/surface"
	"github.com/specrig/specrig-go/trace"
)

// Failures any service may have, whatever its cases say.
var anyones = []string{"Unavailable", "DeadlineExceeded", "Canceled", "Unknown", "Internal", trace.NoAnswer}

// refusals are the answers that say no for a reason of the service's own.
func refusals(answers []string) []string {
	var out []string
	for _, a := range answers {
		status, _ := cutRefusal(a)
		switch {
		case status == "OK", slices.Contains(anyones, status):
		case strings.HasPrefix(status, "HTTP ") && !strings.HasPrefix(status, "HTTP 4"):
		default:
			out = append(out, a)
		}
	}
	return out
}

func cutRefusal(a string) (status, name string) {
	if a == trace.NoAnswer {
		return a, ""
	}
	if code, ok := strings.CutPrefix(a, "HTTP "); ok {
		code, name, _ = strings.Cut(code, " ")
		return "HTTP " + code, name
	}
	status, name, _ = strings.Cut(a, " ")
	return status, name
}

// absent are the refusals of has that lacks holds neither by name nor, on either
// side, by a nameless one of the same status.
func absent(has, lacks []string) []string {
	var out []string
	for _, a := range has {
		status, name := cutRefusal(a)
		if !slices.ContainsFunc(lacks, func(b string) bool {
			s, n := cutRefusal(b)
			return s == status && (n == name || n == "" || name == "")
		}) {
			out = append(out, a)
		}
	}
	return out
}

// disagree holds a sender's output against the receiver's input. A record written
// before answers were kept says nothing.
func disagree(out Output, in Input) (neverMet, neverGiven []string) {
	if len(out.Answers) == 0 {
		return nil, nil
	}
	gives, gets := in.refusals(), refusals(out.Answers)
	return absent(gives, gets), absent(gets, gives)
}

func (in Input) refusals() []string {
	var gives []string
	for _, b := range in.Branches {
		if b.refused() {
			gives = append(gives, b.Refusal)
		}
	}
	slices.Sort(gives)
	return refusals(slices.Compact(gives))
}

// Disagreements are the links of a service in the set below root whose two sides'
// cases disagree on a refusal. One of calls, as a surface writes them, that no case
// of the service sends yet has met none.
func Disagreements(root, service string, calls []string) ([]Link, error) {
	p, err := load(root)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(p.surfaces, func(s surface.Surface) bool { return s.Service != service }) {
		return nil, fmt.Errorf("no service but %s has a surface below %s", service, root)
	}
	links, _ := p.links()
	links = slices.DeleteFunc(links, func(l Link) bool { return l.From != service && l.To != service })
	for _, call := range calls {
		sent := func(o Output) bool { return surface.Takes(o.Message, call) }
		if !slices.ContainsFunc(p.services[service].doc.Outputs, sent) {
			links = append(links, p.unsent(service, call)...)
		}
	}
	return slices.DeleteFunc(links, func(l Link) bool { return len(l.NeverMet)+len(l.NeverGiven) == 0 }), nil
}

func (p project) unsent(from, call string) []Link {
	kind := "http"
	if strings.HasPrefix(call, "/") {
		kind = "grpc"
	}
	receivers, _ := surface.Receivers(p.surfaces, from, kind, call)
	var links []Link
	for _, s := range p.surfaces {
		if s.Service == from || !slices.Contains(receivers, s.Service) {
			continue
		}
		names := []string{call}
		if kind == "http" {
			names = surface.Routes(s, call)
		}
		for _, name := range names {
			l := Link{From: from, To: s.Service, Message: kind + " " + name}
			l.NeverMet = p.steps[s.Service+": "+l.Message].input.refusals()
			links = append(links, l)
		}
	}
	return links
}
