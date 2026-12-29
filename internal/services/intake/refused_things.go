package intake

import (
	"regexp"
	"strings"
)

// The parts of refusedThingPattern. A refusal never goes over a line end, so the words are joined by spaces and tabs only.
const (
	// refusingWords say that the person does not want what follows.
	refusingWords = `(?:no|without|never|zero|not[ \t]+(?:by|via|an?)|(?:do|does|should|must)[ \t]+not|(?:do|does|should|must)n['’]?t)`
	// smallWords can stand between the refusing word and the thing: "no need to email", "do not send it to my Gmail".
	smallWords = `(?:(?:an?|any|the|my|me|us|it|to|by|via|use|using|send|sends|sending|more|want|need|get|receive)[ \t]+)*`
	// oneThing is the refused thing itself, such as email or e-mail.
	oneThing = `[\p{L}\p{N}]+(?:-[\p{L}\p{N}]+)*`
	// nextThing is a further thing of a list, with its article.
	nextThing = `(?:(?:an?|any|the)[ \t]+)?` + oneThing
	// listWithOr is the rest of "email, Slack or Twitter".
	listWithOr = `(?:(?:,[ \t]*` + nextThing + `)*,?[ \t]+(?:or|nor)[ \t]+` + nextThing + `)+`
	// listWithAnd is the rest of "emails and tweets". It must end its part of the sentence, because "no email and tweet the
	// news" asks for a tweet.
	listWithAnd = `(?:,[ \t]*` + nextThing + `)*,?[ \t]+and[ \t]+` + nextThing + `[ \t]*(?:[.,;!?\n]|$)`
)

// refusedThingPattern finds the things a person does not want: "no email", "I don't want an email", "not by email", "no
// email, Slack or Twitter".
var refusedThingPattern = regexp.MustCompile(
	`(?i)\b` + refusingWords + `[ \t]+` + smallWords + oneThing + `(?:` + listWithAnd + `|` + listWithOr + `)?`)

// sentenceEndPattern finds where a sentence ends. The dot inside example.com ends none.
var sentenceEndPattern = regexp.MustCompile(`[.!?](?:\s|$)|\n`)

// limitWordPattern finds a word right after a refused thing that only limits it: "never send an email before I approve it",
// "no emails longer than 100 words", "I don't want to send emails by hand". The person does want the thing.
var limitWordPattern = regexp.MustCompile(`(?i)\b(?:without|until|till|unless|before|if|when|except|twice|again|than|who|that|which|approved?|` +
	`automatically|on[ \t]+its[ \t]+own|by[ \t]+itself|manually|by[ \t]+hand|myself|ourselves|on[ \t]+(?:weekends?|weekdays?|holidays?|(?:mon|tues|wednes|thurs|fri|satur|sun)days?))\b`)

// noLimitPattern finds words that look like a limit but are none: "no email when it is done", "no Gmail if possible", "no
// email and without an account".
var noLimitPattern = regexp.MustCompile(`(?i)\bif[ \t]+possible\b|\b(?:and|or|nor)[ \t]+without\b|` +
	`\bwhen[ \t]+(?:(?:it|this|that|everything)(?:[ \t]+is|['’]s)[ \t]+)?(?:done|finished|ready|complete)\b`)

// approvalPattern finds a person's yes later in the sentence: "never send an email, unless I approve it".
var approvalPattern = regexp.MustCompile(`(?i)\b(?:unless|until|till)[ \t]+(?:i|we|my|someone)\b|\bdrafts?[ \t]+first\b|\bonly[ \t]+(?:(?:make|create|write)[ \t]+)?drafts?\b|` +
	`\bwithout[ \t]+(?:\S+[ \t]+){0,3}(?:approval|permission|consent|confirmation|asking|yes|ok|okay)\b`)

// nextRefusalPattern finds the start of another refusal in the same sentence. An approval after it belongs to that one.
var nextRefusalPattern = regexp.MustCompile(`(?i)\b(?:no|never|do[ \t]+not|don['’]?t)[ \t]`)

// WithoutRefusedThings drops what the text says the person does not want, so that a word search over the rest finds only
// what they do want. A thing that is only limited or waits for a yes stays, because the person does want it.
// It knows the usual wordings, not every sentence.
func WithoutRefusedThings(text string) string {
	kept := ""
	keptUntil := 0
	for _, position := range refusedThingPattern.FindAllStringIndex(text, -1) {
		start := position[0]
		// A list that ends in "and" takes its closing mark with it, which still ends the sentence here.
		end := start + len(strings.TrimRight(text[start:position[1]], " \t\n.,;!?"))
		if isOnlyLimited(textBefore(text[end:], sentenceEndPattern)) {
			continue
		}
		kept += text[keptUntil:start] + " "
		keptUntil = end
	}
	return kept + text[keptUntil:]
}

// isOnlyLimited reports whether the rest of a sentence limits the thing refused before it, instead of refusing it. A
// limit stands before the next comma; a person's yes may come later in the sentence.
func isOnlyLimited(restOfSentence string) bool {
	restOfClause, laterText, _ := strings.Cut(strings.ReplaceAll(restOfSentence, ";", ","), ",")
	if limitWordPattern.MatchString(noLimitPattern.ReplaceAllString(restOfClause, " ")) {
		return true
	}
	return approvalPattern.MatchString(textBefore(laterText, nextRefusalPattern))
}

// textBefore returns the text up to the first place the pattern finds, or the whole text.
func textBefore(text string, pattern *regexp.Regexp) string {
	if position := pattern.FindStringIndex(text); position != nil {
		return text[:position[0]]
	}
	return text
}
