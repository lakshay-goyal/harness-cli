package webadapters

import (
	"html"
	"strings"

	"harness_cli/internal/types"
)

// Markup markers the HTML scanner looks for (spec S31 §4.5).
const (
	htmlCommentStart     = "<!--"
	htmlCommentEnd       = "-->"
	htmlDeclarationStart = "<!"
	htmlInstructionStart = "<?"
	htmlEndTagStart      = "</"
	htmlTagClose         = ">"
	htmlTitleTag         = "title"
	htmlHeadTag          = "head"
	htmlBodyTag          = "body"
	extractedLineBreak   = "\n"
	extractedWordSpace   = " "
)

// htmlTextScanner walks an HTML page once, by hand, and collects its visible text. It never fails:
// anything it cannot read as markup is kept as text, and an unclosed element simply runs to the end.
type htmlTextScanner struct {
	content    string
	position   int
	text       strings.Builder
	title      string
	titleFound bool
	insideHead bool
}

// ExtractTextFromHTML is the stdlib extractor (R08). It never fails.
// It drops comments and hidden elements, keeps the first title apart, turns block tags into line breaks,
// decodes entities and tidies the whitespace of every line.
func ExtractTextFromHTML(htmlContent string) types.ExtractedText {
	scanner := &htmlTextScanner{content: htmlContent}
	for scanner.position < len(scanner.content) {
		scanner.scanNextPiece()
	}
	return types.ExtractedText{
		Text:      tidyExtractedLines(scanner.text.String()),
		Title:     scanner.title,
		Extractor: ExtractorGo,
	}
}

// scanNextPiece reads the text up to the next "<", or the markup that starts there.
func (scanner *htmlTextScanner) scanNextPiece() {
	rest := scanner.content[scanner.position:]
	nextMarkup := strings.Index(rest, "<")
	if nextMarkup < 0 {
		scanner.addText(rest)
		scanner.position = len(scanner.content)
		return
	}
	if nextMarkup > 0 {
		scanner.addText(rest[:nextMarkup])
		scanner.position += nextMarkup
		return
	}
	scanner.scanMarkup(rest)
}

// scanMarkup handles one comment, declaration, processing instruction, start tag or end tag.
// A "<" that starts none of them is ordinary text.
func (scanner *htmlTextScanner) scanMarkup(rest string) {
	switch {
	case strings.HasPrefix(rest, htmlCommentStart):
		scanner.skipPast(len(htmlCommentStart), htmlCommentEnd)
	case strings.HasPrefix(rest, htmlDeclarationStart), strings.HasPrefix(rest, htmlInstructionStart):
		scanner.skipPast(len(htmlDeclarationStart), htmlTagClose)
	case startsWithLetterAt(rest, 1):
		scanner.scanStartTag()
	case strings.HasPrefix(rest, htmlEndTagStart) && startsWithLetterAt(rest, 2):
		scanner.scanEndTag()
	default:
		scanner.addText("<")
		scanner.position++
	}
}

// scanStartTag reads a start tag and acts on it: the title is captured, hidden elements are skipped,
// and head/body switch the head flag.
func (scanner *htmlTextScanner) scanStartTag() {
	tagName, tagEnd, selfClosing := readHTMLTag(scanner.content, scanner.position+1)
	scanner.position = tagEnd
	// HTML5 lets a page leave out </head> and <body>; like a browser, the first tag that cannot live
	// in the head closes it, so the page's text is not lost.
	if !canStayInHTMLHead(tagName) {
		scanner.insideHead = false
	}
	switch {
	case selfClosing:
		// A tag like <svg/> has no content to skip.
	case tagName == htmlTitleTag:
		scanner.readTitle()
	case tagName == htmlHeadTag:
		scanner.insideHead = true
	case tagName == htmlBodyTag:
		scanner.insideHead = false
	case isHiddenHTMLElement(tagName):
		scanner.skipElementContent(tagName)
	}
	scanner.addSeparator(tagName)
}

// scanEndTag reads an end tag; </head> ends the head.
func (scanner *htmlTextScanner) scanEndTag() {
	tagName, tagEnd, _ := readHTMLTag(scanner.content, scanner.position+len(htmlEndTagStart))
	scanner.position = tagEnd
	if tagName == htmlHeadTag {
		scanner.insideHead = false
	}
	scanner.addSeparator(tagName)
}

// readTitle captures the raw text up to </title> as the page title (only the first title counts).
func (scanner *htmlTextScanner) readTitle() {
	titleText := scanner.skipElementContent(htmlTitleTag)
	if scanner.titleFound {
		return
	}
	scanner.title = strings.Join(strings.FieldsFunc(textWithPlainSpaces(html.UnescapeString(titleText)), isASCIISpace), extractedWordSpace)
	scanner.titleFound = true
}

// skipElementContent moves past the element's raw content and its end tag, and returns the content.
// Without an end tag the rest of the page is the content.
func (scanner *htmlTextScanner) skipElementContent(tagName string) string {
	contentStart := scanner.position
	endTagStart := indexIgnoringASCIICase(scanner.content, contentStart, htmlEndTagStart+tagName)
	if endTagStart < 0 {
		scanner.position = len(scanner.content)
		return scanner.content[contentStart:]
	}
	_, tagEnd, _ := readHTMLTag(scanner.content, endTagStart+len(htmlEndTagStart))
	scanner.position = tagEnd
	return scanner.content[contentStart:endTagStart]
}

// skipPast moves past the next marker found after skipping the first `from` bytes, or to the end.
func (scanner *htmlTextScanner) skipPast(from int, marker string) {
	markerIndex := strings.Index(scanner.content[scanner.position+from:], marker)
	if markerIndex < 0 {
		scanner.position = len(scanner.content)
		return
	}
	scanner.position += from + markerIndex + len(marker)
}

// addText decodes entities and keeps the text, unless it is inside the head. Raw line breaks are only
// whitespace in HTML, so they become spaces; real line breaks come from block tags.
func (scanner *htmlTextScanner) addText(rawText string) {
	if scanner.insideHead {
		return
	}
	scanner.text.WriteString(textWithPlainSpaces(html.UnescapeString(rawText)))
}

// addSeparator writes a line break for a block tag and a space for any other tag.
func (scanner *htmlTextScanner) addSeparator(tagName string) {
	if isHTMLBlockTag(tagName) {
		scanner.text.WriteString(extractedLineBreak)
		return
	}
	scanner.text.WriteString(extractedWordSpace)
}

// readHTMLTag reads the tag name starting at nameStart and finds the tag's closing ">", skipping quoted
// attribute values. It returns the lower-case name, the index just after ">" and whether the tag ends in "/>".
func readHTMLTag(content string, nameStart int) (string, int, bool) {
	nameEnd := nameStart
	for nameEnd < len(content) && isTagNameCharacter(content[nameEnd]) {
		nameEnd++
	}
	tagName := strings.ToLower(content[nameStart:nameEnd])
	afterTag, selfClosing := findTagEnd(content, nameEnd)
	return tagName, afterTag, selfClosing
}

// findTagEnd scans from the end of the tag name to the closing ">", skipping quoted attribute values. It
// returns the index just after ">" (or the content length when there is none) and whether the tag ends in "/>".
func findTagEnd(content string, from int) (int, bool) {
	openQuote := byte(0)
	previousCharacter := byte(0)
	for index := from; index < len(content); index++ {
		character := content[index]
		if openQuote != 0 {
			if character == openQuote {
				openQuote = 0
			}
			continue
		}
		if startsQuotedValue(character, previousCharacter) {
			openQuote = character
			continue
		}
		if character == '>' {
			return index + 1, previousCharacter == '/'
		}
		if !isASCIISpace(rune(character)) {
			previousCharacter = character
		}
	}
	return len(content), false
}

// startsQuotedValue reports whether a quote character right after "=" opens an attribute value.
func startsQuotedValue(character byte, previousCharacter byte) bool {
	return (character == '"' || character == '\'') && previousCharacter == '='
}

// tidyExtractedLines collapses the whitespace inside every line, drops empty lines and joins the rest.
func tidyExtractedLines(text string) string {
	lines := []string{}
	for _, line := range strings.Split(text, extractedLineBreak) {
		words := strings.FieldsFunc(line, isASCIISpace)
		if len(words) == 0 {
			continue
		}
		lines = append(lines, strings.Join(words, extractedWordSpace))
	}
	return strings.Join(lines, extractedLineBreak)
}

// textWithPlainSpaces turns every ASCII whitespace character into a plain space. Other spaces, such as the
// no-break space, are kept: quote matching normalises them later.
func textWithPlainSpaces(text string) string {
	return strings.Map(plainSpaceFor, text)
}

// plainSpaceFor maps one ASCII whitespace character to a space and keeps every other character.
func plainSpaceFor(character rune) rune {
	if isASCIISpace(character) {
		return ' '
	}
	return character
}

// isASCIISpace reports whether a character is HTML whitespace (space, tab, line feed, carriage return, form feed)
// or a vertical tab.
func isASCIISpace(character rune) bool {
	return character == ' ' || character == '\t' || character == '\n' || character == '\r' || character == '\f' || character == '\v'
}

// startsWithLetterAt reports whether text has an ASCII letter at index.
func startsWithLetterAt(text string, index int) bool {
	if index >= len(text) {
		return false
	}
	character := text[index]
	return (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
}

// isTagNameCharacter reports whether a byte can be part of a tag name.
func isTagNameCharacter(character byte) bool {
	isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
	isDigit := character >= '0' && character <= '9'
	return isLetter || isDigit || character == '-' || character == ':'
}

// indexIgnoringASCIICase finds needle (ASCII) in text from index `from` on, ignoring ASCII letter case.
func indexIgnoringASCIICase(text string, from int, needle string) int {
	for index := from; index+len(needle) <= len(text); index++ {
		if strings.EqualFold(text[index:index+len(needle)], needle) {
			return index
		}
	}
	return -1
}

// isHiddenHTMLElement reports whether an element's content is never visible text (§4.5).
// The head is handled apart, because its title is kept.
func isHiddenHTMLElement(tagName string) bool {
	switch tagName {
	case "script", "style", "noscript", "template", "svg":
		return true
	}
	return false
}

// canStayInHTMLHead reports whether a start tag may appear inside the head without closing it.
// The html and head tags are listed too, because a browser ignores them there.
func canStayInHTMLHead(tagName string) bool {
	switch tagName {
	case "html", "head", "title", "meta", "link", "base", "style", "script", "noscript", "template":
		return true
	}
	return false
}

// isHTMLBlockTag reports whether a tag starts a new line (§4.5).
func isHTMLBlockTag(tagName string) bool {
	switch tagName {
	case "address", "article", "aside", "blockquote", "br", "dd", "div", "dl", "dt", "figcaption", "figure",
		"footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main", "nav", "ol", "p",
		"pre", "section", "table", "td", "th", "tr", "ul":
		return true
	}
	return false
}
