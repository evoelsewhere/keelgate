package identity

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

const svgNamespace = "http://www.w3.org/2000/svg"

// A small file can still be heavy to draw, and the sign-in page draws the logo for everyone.
const (
	// maxSVGDepth is how deep elements may stand inside each other.
	maxSVGDepth = 100
	// maxSVGDrawn is how many elements may be drawn, with each repeated shape counted as often as it is repeated.
	maxSVGDrawn = 100_000
)

// svgElements are the elements a drawing needs. Everything else of the namespace is refused: script and foreignObject,
// the animations, which can change a link, and feImage, which loads a file.
var svgElements = set("svg", "g", "defs", "symbol", "use", "title", "desc", "metadata", "style",
	"path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "image",
	"text", "tspan", "textPath", "switch", "view",
	"linearGradient", "radialGradient", "stop", "pattern", "clipPath", "mask", "marker",
	"filter", "feBlend", "feColorMatrix", "feComponentTransfer", "feComposite", "feConvolveMatrix", "feDiffuseLighting",
	"feDisplacementMap", "feDistantLight", "feDropShadow", "feFlood", "feFuncA", "feFuncB", "feFuncG", "feFuncR",
	"feGaussianBlur", "feMerge", "feMergeNode", "feMorphology", "feOffset", "fePointLight", "feSpecularLighting",
	"feSpotLight", "feTile", "feTurbulence")

// svgMetadataNamespaces are those drawing programs write their own notes in. A browser ignores the elements.
var svgMetadataNamespaces = set(
	"http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd",
	"http://www.inkscape.org/namespaces/inkscape",
	"http://www.w3.org/1999/02/22-rdf-syntax-ns#",
	"http://creativecommons.org/ns#",
	"http://web.resource.org/cc/",
	"http://purl.org/dc/elements/1.1/",
	"http://www.bohemiancoding.com/sketch/ns",
	"http://www.serif.com/",
)

// embeddedPicture is a picture inside the file. An SVG inside the SVG is none: it would need this check again.
var embeddedPicture = regexp.MustCompile(`(?i)^data:image/(?:png|jpeg|jpg|gif|webp);base64,`)

// cssURL finds the addresses in a style.
var cssURL = regexp.MustCompile(`(?i)url\(\s*["']?([^"')\s]*)`)

// svgEncoding finds the encoding an XML declaration names. encoding/xml misses one with a space before the "=", and
// would read the file in another encoding than a browser.
var svgEncoding = regexp.MustCompile(`encoding\s*=\s*["']([^"']*)`)

func set(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

func badSVG(format string, args ...any) error {
	return fmt.Errorf("%w: the SVG "+format, append([]any{platformsettings.ErrInvalid}, args...)...)
}

// CheckSVG refuses an SVG with anything that runs, loads or links, and one that is too heavy to draw. It is the first of
// three guards: the file is also served with a policy that stops scripts, and drawn only as an image.
func CheckSVG(data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	dec.CharsetReader = func(string, io.Reader) (io.Reader, error) { return nil, errors.New("save the file as UTF-8") }
	c := svgCheck{parts: map[string]*svgPart{"": {}}}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return badSVG("cannot be read: %v", err)
		}
		if err := c.token(tok); err != nil {
			return err
		}
	}
	if !c.rooted {
		return badSVG("has no <svg> element")
	}
	return c.checkDrawn()
}

// svgCheck is the state of one check.
type svgCheck struct {
	rooted bool
	open   []svgOpen
	// parts holds what each id names, and the whole file under "".
	parts map[string]*svgPart
}

// svgOpen is an element that has not ended.
type svgOpen struct {
	id string
	// css is the text of a <style>, nil for another element. A comment or CDATA can cut it into pieces.
	css *strings.Builder
}

// svgPart is an element with an id.
type svgPart struct {
	// elements counts it and those inside it.
	elements int
	// refs are the ids that it and those inside it draw as well.
	refs []string
	// drawn is elements with those of the refs, once it is known.
	drawn int
	busy  bool
}

func (c *svgCheck) token(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.ProcInst:
		if t.Target != "xml" {
			return badSVG("has a processing instruction (<?%s?>)", t.Target)
		}
		if m := svgEncoding.FindSubmatch(t.Inst); m != nil && !strings.EqualFold(string(m[1]), "utf-8") {
			return badSVG("is written in %s; save the file as UTF-8", m[1])
		}
	case xml.Directive:
		// The document type of the W3C declares nothing here. One with declarations of its own can hold entities.
		d := string(t)
		if !strings.HasPrefix(d, "DOCTYPE svg PUBLIC \"-//W3C//DTD SVG") || strings.Contains(d, "[") {
			return badSVG("declares entities or a document type of its own; export it as a plain SVG")
		}
	case xml.StartElement:
		return c.start(t)
	case xml.EndElement:
		last := c.open[len(c.open)-1]
		c.open = c.open[:len(c.open)-1]
		if last.css == nil {
			return nil
		}
		// Which shapes a rule of the sheet is for is not read, so what it draws counts once.
		refs, err := checkSVGStyle(last.css.String())
		c.refer(refs)
		return err
	case xml.CharData:
		if len(c.open) > 0 && c.open[len(c.open)-1].css != nil {
			c.open[len(c.open)-1].css.Write(t)
		}
	}
	return nil
}

// allowed refuses an element that may not stand where it does.
func (c *svgCheck) allowed(name xml.Name) error {
	drawn := name.Space == svgNamespace
	switch {
	case !c.rooted && (!drawn || name.Local != "svg"):
		return badSVG("must start with <svg xmlns=%q>", svgNamespace)
	case drawn && !svgElements[name.Local]:
		return badSVG("has a <%s> element, which a logo may not have", name.Local)
	case !drawn && !svgMetadataNamespaces[name.Space]:
		return badSVG("has a <%s> element that is not part of SVG", name.Local)
	case len(c.open) >= maxSVGDepth:
		return badSVG("has more than %d elements inside each other", maxSVGDepth)
	}
	return nil
}

func (c *svgCheck) start(t xml.StartElement) error {
	if err := c.allowed(t.Name); err != nil {
		return err
	}
	drawn := t.Name.Space == svgNamespace
	c.rooted = true
	el := svgOpen{}
	if drawn && t.Name.Local == "style" {
		el.css = &strings.Builder{}
	}
	var refs []string
	for _, a := range t.Attr {
		found, err := checkSVGAttr(a, drawn)
		if err != nil {
			return err
		}
		refs = append(refs, found...)
		if a.Name.Space == "" && a.Name.Local == "id" {
			el.id = a.Value
		}
	}
	c.open = append(c.open, el)
	for part := range c.around {
		part.elements++
	}
	c.refer(refs)
	return nil
}

// around yields the whole file and the parts the open elements belong to.
func (c *svgCheck) around(yield func(*svgPart) bool) {
	if !yield(c.parts[""]) {
		return
	}
	for _, el := range c.open {
		if el.id == "" {
			continue
		}
		if c.parts[el.id] == nil {
			c.parts[el.id] = &svgPart{}
		}
		if !yield(c.parts[el.id]) {
			return
		}
	}
}

func (c *svgCheck) refer(ids []string) {
	if len(ids) == 0 {
		return
	}
	for part := range c.around {
		part.refs = append(part.refs, ids...)
	}
}

// checkDrawn refuses a file whose shapes repeat each other so often that a browser would hang: ten levels of ten <use>
// each draw ten thousand million shapes.
func (c *svgCheck) checkDrawn() error {
	drawn, err := c.drawn("")
	if err == nil && drawn > maxSVGDrawn {
		return badSVG("draws more than %d elements with its repeated shapes", maxSVGDrawn)
	}
	return err
}

// drawn counts the elements the part draws, and stops counting above the limit.
func (c *svgCheck) drawn(id string) (int, error) {
	part := c.parts[id]
	switch {
	case part == nil:
		return 0, nil
	case part.busy:
		return 0, badSVG("has a shape that refers to itself")
	case part.drawn > 0:
		return part.drawn, nil
	}
	part.busy = true
	sum := part.elements
	for _, ref := range part.refs {
		n, err := c.drawn(ref)
		if err != nil {
			return 0, err
		}
		if sum += n; sum > maxSVGDrawn {
			sum = maxSVGDrawn + 1
			break
		}
	}
	part.busy = false
	part.drawn = sum
	return sum, nil
}

// checkSVGAttr returns the ids the attribute refers to.
func checkSVGAttr(a xml.Attr, drawn bool) ([]string, error) {
	name := a.Name.Local
	switch {
	case a.Name.Space == "xmlns" || (a.Name.Space == "" && name == "xmlns"):
		return nil, nil
	case len(name) > 2 && strings.EqualFold(name[:2], "on"):
		return nil, badSVG("has the event attribute %s", name)
	case name == "base" && a.Name.Space != "":
		return nil, badSVG("has the attribute xml:base")
	case !drawn:
		return nil, nil
	case strings.EqualFold(name, "href") || strings.EqualFold(name, "src"):
		value := strings.Trim(a.Value, " \t\r\n\f")
		if value != "" && !insideFile(value) {
			return nil, badSVG("refers to something outside the file (%s)", name)
		}
		return idsOf(value), nil
	case a.Name.Space != "":
		return nil, nil
	}
	return checkSVGStyle(a.Value)
}

// insideFile reports whether an address stays in the file: a part of it, or a picture it holds.
func insideFile(address string) bool {
	return strings.HasPrefix(address, "#") || embeddedPicture.MatchString(address)
}

// idsOf returns the id an address in the file names, none for a picture.
func idsOf(address string) []string {
	id, ok := strings.CutPrefix(address, "#")
	if !ok || id == "" {
		return nil
	}
	// A browser reads %61 as the letter a.
	if plain, err := url.PathUnescape(id); err == nil {
		id = plain
	}
	return []string{id}
}

// checkSVGStyle refuses CSS that loads something and returns the ids it refers to. An attribute such as fill is CSS too.
func checkSVGStyle(css string) ([]string, error) {
	// An escape can spell url( in other letters.
	if strings.Contains(css, `\`) {
		return nil, badSVG("has a style with a backslash")
	}
	lower := strings.ToLower(css)
	for _, word := range []string{"@import", "image-set(", "image(", "src(", "expression(", "javascript:"} {
		if strings.Contains(lower, word) {
			return nil, badSVG("has a style that loads or runs something (%s)", strings.TrimSuffix(word, "("))
		}
	}
	var ids []string
	for _, m := range cssURL.FindAllStringSubmatch(css, -1) {
		if !insideFile(m[1]) {
			return nil, badSVG("has a style that refers to something outside the file")
		}
		ids = append(ids, idsOf(m[1])...)
	}
	return ids, nil
}
