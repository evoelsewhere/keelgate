package identity

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

const svgNamespace = "http://www.w3.org/2000/svg"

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
var embeddedPicture = regexp.MustCompile(`^data:image/(?:png|jpeg|jpg|gif|webp);base64,`)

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

// CheckSVG refuses an SVG with anything that runs, loads or links. It is the first of three guards: the file is also
// served with a policy that stops scripts, and drawn only as an image.
func CheckSVG(data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	var c svgCheck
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
	return c.nestedUse()
}

// svgCheck is the state of one check.
type svgCheck struct {
	rooted bool
	open   []svgOpen
	// used holds the ids <use> elements draw, and uses the ids around each of them.
	used map[string]bool
	uses [][]string
}

// svgOpen is an element that has not ended.
type svgOpen struct {
	id    string
	style bool
}

func (c *svgCheck) token(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.ProcInst:
		if t.Target != "xml" {
			return badSVG("has a processing instruction (<?%s?>)", t.Target)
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
		c.open = c.open[:len(c.open)-1]
	case xml.CharData:
		if len(c.open) > 0 && c.open[len(c.open)-1].style {
			return checkSVGStyle(string(t))
		}
	}
	return nil
}

func (c *svgCheck) start(t xml.StartElement) error {
	drawn := t.Name.Space == svgNamespace
	switch {
	case !c.rooted && (!drawn || t.Name.Local != "svg"):
		return badSVG("must start with <svg xmlns=%q>", svgNamespace)
	case drawn && !svgElements[t.Name.Local]:
		return badSVG("has a <%s> element, which a logo may not have", t.Name.Local)
	case !drawn && !svgMetadataNamespaces[t.Name.Space]:
		return badSVG("has a <%s> element that is not part of SVG", t.Name.Local)
	}
	c.rooted = true
	el := svgOpen{style: drawn && t.Name.Local == "style"}
	for _, a := range t.Attr {
		if err := checkSVGAttr(a, drawn); err != nil {
			return err
		}
		if a.Name.Space == "" && a.Name.Local == "id" {
			el.id = a.Value
		}
		if target, ok := strings.CutPrefix(strings.TrimSpace(a.Value), "#"); ok && drawn && t.Name.Local == "use" && a.Name.Local == "href" {
			c.use(target)
		}
	}
	c.open = append(c.open, el)
	return nil
}

func (c *svgCheck) use(target string) {
	if c.used == nil {
		c.used = map[string]bool{}
	}
	c.used[target] = true
	var around []string
	for _, el := range c.open {
		if el.id != "" {
			around = append(around, el.id)
		}
	}
	c.uses = append(c.uses, around)
}

// nestedUse refuses a shape that is drawn by <use> and holds a <use> itself: a few levels of it draw millions of shapes.
func (c *svgCheck) nestedUse() error {
	for _, around := range c.uses {
		if slices.ContainsFunc(around, func(id string) bool { return c.used[id] }) {
			return badSVG("repeats a shape that repeats another one with <use>")
		}
	}
	return nil
}

func checkSVGAttr(a xml.Attr, drawn bool) error {
	name := a.Name.Local
	switch {
	case a.Name.Space == "xmlns" || (a.Name.Space == "" && name == "xmlns"):
		return nil
	case len(name) > 2 && strings.EqualFold(name[:2], "on"):
		return badSVG("has the event attribute %s", name)
	case name == "base" && a.Name.Space != "":
		return badSVG("has the attribute xml:base")
	case !drawn:
		return nil
	case strings.EqualFold(name, "href") || strings.EqualFold(name, "src"):
		if value := strings.TrimSpace(a.Value); value != "" && !insideFile(value) {
			return badSVG("refers to something outside the file (%s)", name)
		}
		return nil
	case a.Name.Space != "":
		return nil
	}
	return checkSVGStyle(a.Value)
}

// insideFile reports whether an address stays in the file: a part of it, or a picture it holds.
func insideFile(address string) bool {
	return strings.HasPrefix(address, "#") || embeddedPicture.MatchString(address)
}

// checkSVGStyle refuses CSS that loads something. An attribute such as fill is CSS too.
func checkSVGStyle(css string) error {
	// An escape can spell url( in other letters.
	if strings.Contains(css, `\`) {
		return badSVG("has a style with a backslash")
	}
	lower := strings.ToLower(css)
	for _, word := range []string{"@import", "image-set(", "image(", "src(", "expression(", "javascript:"} {
		if strings.Contains(lower, word) {
			return badSVG("has a style that loads or runs something (%s)", strings.TrimSuffix(word, "("))
		}
	}
	for rest := lower; ; {
		_, after, found := strings.Cut(rest, "url(")
		if !found {
			return nil
		}
		if !insideFile(strings.TrimLeft(after, " \t\r\n\"'")) {
			return badSVG("has a style that refers to something outside the file")
		}
		rest = after
	}
}
