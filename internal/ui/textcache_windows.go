//go:build windows

package ui

// layoutKey is everything a DirectWrite text layout depends on. The position
// and colour are applied when the layout is drawn, so they are not part of it.
type layoutKey struct {
	text  string
	w, h  float32
	style TextStyle
}

// layoutCache keeps the text layouts of the current and the previous frame.
// A redraw of an unchanged screen, such as an ambient drift frame, then draws
// every string from a layout DirectWrite has already shaped. A layout unused
// for a whole frame is released at the end of the next one.
type layoutCache struct {
	current, previous map[layoutKey]*comObject
	built             int // layouts created since the device started; read by tests
}

func (c *layoutCache) get(key layoutKey) *comObject {
	if layout := c.current[key]; layout != nil {
		return layout
	}
	layout := c.previous[key]
	if layout == nil {
		return nil
	}
	delete(c.previous, key)
	c.keep(key, layout)
	return layout
}

func (c *layoutCache) keep(key layoutKey, layout *comObject) {
	if c.current == nil {
		c.current = make(map[layoutKey]*comObject)
	}
	c.current[key] = layout
}

// endFrame releases the layouts the frame did not draw.
func (c *layoutCache) endFrame() {
	for _, layout := range c.previous {
		layout.release()
	}
	c.previous, c.current = c.current, nil
}

func (c *layoutCache) held() int { return len(c.current) + len(c.previous) }

func (c *layoutCache) release() {
	c.endFrame()
	c.endFrame()
}
