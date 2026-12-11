package ui

import (
	"html"
	"net/url"
	"strconv"
	"strings"
)

// RepoURL is where the share tag points until Kirameki has its own site.
const RepoURL = "https://github.com/mariyaholic/kirameki"

// ShareTagText is the line the share tag adds under the link.
const ShareTagText = "▶ watching with Kirameki"

// ShareLink is the original link to card: youtu.be for YouTube, otherwise the
// page the card came from. With posSec above zero a YouTube link starts there;
// other sites have no common way to say where to start.
func ShareLink(card MediaCard, posSec float64) string {
	if strings.EqualFold(card.Platform, "youtube") && card.ID != "" {
		link := "https://youtu.be/" + url.PathEscape(card.ID)
		if t := int(posSec); t > 0 {
			link += "?t=" + strconv.Itoa(t)
		}
		return link
	}
	return card.URL
}

// ShareText returns what Share puts on the clipboard, as plain text and as an
// HTML fragment. The tag line follows the link when tag is true.
func ShareText(card MediaCard, posSec float64, tag, fromTime bool) (text, fragment string) {
	if !fromTime {
		posSec = 0
	}
	link := ShareLink(card, posSec)
	if link == "" {
		return "", ""
	}
	text = link
	fragment = `<a href="` + html.EscapeString(link) + `">` + html.EscapeString(link) + `</a>`
	if tag {
		text += "\r\n" + ShareTagText + " · " + RepoURL
		fragment += `<br>` + html.EscapeString(ShareTagText) + ` · <a href="` + RepoURL + `">` + RepoURL + `</a>`
	}
	return text, fragment
}

// clipboardHTML wraps fragment in the Windows "HTML Format" clipboard layout:
// a header of byte offsets into the UTF-8 document that follows it.
func clipboardHTML(fragment string) []byte {
	const header = "Version:0.9\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	const pre, post = "<html><body>\r\n<!--StartFragment-->", "<!--EndFragment-->\r\n</body></html>"
	pad := func(n int) string {
		s := strconv.Itoa(n)
		return strings.Repeat("0", 10-len(s)) + s
	}
	headerLen := len(header) - 4*len("%010d") + 4*10
	startHTML := headerLen
	startFragment := startHTML + len(pre)
	endFragment := startFragment + len(fragment)
	endHTML := endFragment + len(post)
	out := "Version:0.9\r\nStartHTML:" + pad(startHTML) + "\r\nEndHTML:" + pad(endHTML) +
		"\r\nStartFragment:" + pad(startFragment) + "\r\nEndFragment:" + pad(endFragment) + "\r\n" +
		pre + fragment + post
	return []byte(out)
}
