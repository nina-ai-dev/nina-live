package dialoguegate

import "context"

// Forces are what a person's turn can be, as its one interpreter (the voice) names it with each call that asks for
// something (the argument "act"). The gate reads no words to find it out: the interpreter says it, the gate carries
// it, and the agency's rules say what becomes of a deed its words name (nina-narratives ontology/agency: a request
// asks; a question, a supposition, a withdrawal, a report and a farewell leave the deed; a condition makes it wait;
// a statement gives itself to take note of and leaves every other deed). A statement had no word until 2026-12-10:
// a remark about the weather was then a "request", and music began that nobody asked for.
// A step is no turn of the person's: the call is the interpreter's own step toward what the person asked, a deed
// their words do not name (to put a guest on an event it took the event off and made it again: claudia on Pascal,
// 2026-12-13, both said as the request). Her rules take it as hers: a mild one done, a lasting one held for a yes.
var Forces = []string{"request", "question", "supposition", "condition", "withdrawal", "report", "farewell", "statement", "step"}

// Addressees: whom the person's turn was said to, as its interpreter names it with each call (the argument SaidTo; the
// dialogue act's addressee, ISO 24617-2). A turn said to someone else is theirs, whatever it names and even with her
// name in it (claudia's voice explorer, 2026-12-18, case 6: "Nina picked this photo… but Elena, turn that down a
// little" woke her on her name, and she put photos on the screen and asked a light dimmed). The gate reads no words to
// find it out: the interpreter says it. None named: hers (a call with no reading of a turn, an older interpreter).
var Addressees = []string{AddressedHer, AddressedOther, AddressedAll}

// The addressees: her, another person present (named or not), everyone present.
const (
	AddressedHer   = "you"
	AddressedOther = "someone else"
	AddressedAll   = "everyone"
)

// SaidTo is the calls' argument that names the addressee: not "to", which tools of hers take for a recipient (a mail's,
// a card's route).
const SaidTo = "said_to"

// SaidToOther: the gate's reason for a request said to someone else. Its refusal owes the person nothing (quiet: her
// voice is not asked to say a word of it, fsttm-live's dialogue.QuietField).
const SaidToOther = "said to someone else"

// Request is the one force that asks for a deed.
const Request = "request"

// Withdrawal: the person took something back.
const Withdrawal = "withdrawal"

// Question: the person asked about something; a read answers it, and no deed is done for it.
const Question = "question"

// TakenBack: a withdrawal of what is done already asks to undo it (her voice's charter: "when what they took back is
// done already, call what undoes it, as a withdrawal: the home takes it back"). The home's link knows a deed it saw
// done in this run (metis-runtime ontolink: taken_back); a host whose own record keeps what was done (a saved note,
// kept days ago) says so here, done, and the call that undoes it is weighed as the request it then is. Anything else
// is left as it was.
func TakenBack(ctx context.Context, done bool) context.Context {
	if done && Force(ctx) == Withdrawal {
		return WithForce(ctx, Request)
	}
	return ctx
}

// Said: what the turn behind a call was, as its interpreter named it (Force), and where that reading comes from
// (Quote): "heard", the interpreter's words for the call were found in the person's heard turn; "none", it gave none
// that were (the user's decision on s-2d98c0b9: then the reading of a request is the interpreter's alone, and her
// rules hold it for the person's yes, nina-narratives dialogue: requested | unquoted). Quote is "" when no reading
// of a turn is behind the call: a button, a routine, a task's step.
type Said struct{ Force, Quote string }

// The quotes: the reading's words were the person's own (heard), or not (none).
const (
	QuoteHeard = "heard"
	QuoteNone  = "none"
)

type quoteKey struct{}

// WithQuote carries where the reading of the turn a call belongs to comes from ("heard" or "none").
func WithQuote(ctx context.Context, quote string) context.Context {
	return context.WithValue(ctx, quoteKey{}, quote)
}

// SaidOf: the force and quote a call was made with ("" each when no interpreter named one).
func SaidOf(ctx context.Context) Said {
	q, _ := ctx.Value(quoteKey{}).(string)
	return Said{Force: Force(ctx), Quote: q}
}

func knownForce(f string) bool {
	for _, x := range Forces {
		if x == f {
			return true
		}
	}
	return false
}

type forceKey struct{}

// WithForce carries the force of the turn a call belongs to.
func WithForce(ctx context.Context, force string) context.Context {
	return context.WithValue(ctx, forceKey{}, force)
}

// Force: the force a call was made with ("": no interpreter named one: a button, a routine's step, a test).
func Force(ctx context.Context) string {
	f, _ := ctx.Value(forceKey{}).(string)
	return f
}

// Asked: may a tool of the host's own (one the agency does not judge: her notes, what she keeps in mind) write on
// this call? Only a request asks; a call with no force named is not the voice's and is its caller's to answer for.
func Asked(ctx context.Context) bool {
	f := Force(ctx)
	return f == "" || f == Request
}

// NotAsked says to the interpreter why a call that was no request did nothing.
func NotAsked(ctx context.Context) string {
	switch Force(ctx) {
	case "question":
		return "Not done: the person asked about it. Answer them in words; change nothing."
	case "supposition":
		return "Not done: the person asked what would happen, not for it to happen. Say what you would do; change nothing."
	case "condition":
		return "Not done yet: it depends on something that is not known yet. Find that out first, then ask for it as a request."
	case Withdrawal:
		return "Nothing was changed: the person took something back, and this call undoes nothing. Whatever was done before still stands: never say it was undone."
	case "report":
		return "Not done: the person told what somebody else said or wrote. Change nothing on that alone."
	case "step":
		return "Not done: the person did not ask for this; it was a step of your own toward what they asked. Do what they asked as they said it, or ask them first, in words."
	case "farewell":
		return "Not done: the person only ended the conversation."
	case "statement": // a fact to remember, of them or of someone they know ("keep in mind that Ana prefers tea": K7) is memory's
		return "Not done, and nothing was noted here: the person told you how something is, and asked for nothing to be done. " +
			"If their words did ask you for it (remind me, tell me next time), it was a request: call it again with act request. " +
			"What they want you to remember, of themselves or of someone they know, is your memory's: call memory with ask KEEP " +
			"and the fact in their words (it takes a statement), or the home's told card for who somebody is. Never say it was " +
			"noted before one of them says so."
	}
	return "Not done: nobody asked for it."
}
