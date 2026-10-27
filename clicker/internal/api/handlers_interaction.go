package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/vibium/clicker/internal/bidi"
)

// handleVibiumClick handles the vibium:element.click command with actionability checks.
// Supports index param for elements from findAll().
func (r *Router) handleVibiumClick(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := ClickAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"clicked": true})
}

// handleVibiumDblclick handles the vibium:element.dblclick command.
func (r *Router) handleVibiumDblclick(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := DblClickAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"dblclicked": true})
}

// handleVibiumFill handles the vibium:element.fill command.
// Uses JS to set the element value, then dispatches input/change events.
// A contenteditable is typed into instead (fillEditable).
func (r *Router) handleVibiumFill(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)
	value, _ := cmd.Params["value"].(string)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	if _, err := resolveWithActionability(s, context, ep, FillChecks); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	script, args := buildSetValueScript(ep, value)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("fill failed: %w", err))
		return
	}
	if val == "contenteditable" {
		if err := fillEditable(s, context, ep, value); err != nil {
			r.sendError(session, cmd.ID, fmt.Errorf("fill failed: %w", err))
			return
		}
		val = "ok"
	}
	if val != "ok" {
		r.sendError(session, cmd.ID, fmt.Errorf("fill: %s", val))
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"filled": true})
}

// handleVibiumType handles the vibium:element.type command with actionability checks.
// Clicks to focus and types text (does NOT clear first).
func (r *Router) handleVibiumType(session *BrowserSession, cmd bidiCommand) {
	// "value" carries the text to type, leaving "text" as a locator filter
	// (#778). Without it, "text" is the payload and is removed from the
	// params so an old client's payload is not read as a filter.
	text, hasValue := cmd.Params["value"].(string)
	params := cmd.Params
	if !hasValue {
		text, _ = cmd.Params["text"].(string)
		params = make(map[string]interface{})
		for k, v := range cmd.Params {
			if k != "text" {
				params[k] = v
			}
		}
	}
	ep := ExtractElementParams(params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := ClickAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	if err := typeIntoFocused(s, context, ep, text); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"typed": true})
}

// handleVibiumPress handles the vibium:element.press command.
// Clicks to focus, then presses a key (supports combos like "Control+a").
func (r *Router) handleVibiumPress(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)
	key, _ := cmd.Params["key"].(string)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := ClickAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	if _, err := caretToEnd(s, context, ep); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	if err := PressKey(s, context, key); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"pressed": true})
}

// handleVibiumClear handles the vibium:element.clear command.
// Uses JS to clear the element value, or deletes a contenteditable's contents.
func (r *Router) handleVibiumClear(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	if _, err := resolveWithActionability(s, context, ep, FillChecks); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	script, args := buildSetValueScript(ep, "")
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("clear failed: %w", err))
		return
	}
	if val == "contenteditable" {
		if err := fillEditable(s, context, ep, ""); err != nil {
			r.sendError(session, cmd.ID, fmt.Errorf("clear failed: %w", err))
			return
		}
		val = "ok"
	}
	if val != "ok" {
		r.sendError(session, cmd.ID, fmt.Errorf("clear: %s", val))
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"cleared": true})
}

// handleVibiumCheck handles the vibium:element.set command.
// Clicks the checkbox only if it's not already checked.
func (r *Router) handleVibiumCheck(session *BrowserSession, cmd bidiCommand) {
	if value, exists := cmd.Params["value"]; exists {
		selected, ok := value.(bool)
		if !ok {
			r.sendError(session, cmd.ID, fmt.Errorf("set value must be a boolean"))
			return
		}
		if !selected {
			r.handleVibiumUncheck(session, cmd)
			return
		}
	}

	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	checked, err := IsChecked(s, context, ep)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	if !checked {
		if err := ClickAtCenter(s, context, info); err != nil {
			r.sendError(session, cmd.ID, err)
			return
		}
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"checked": true})
}

// handleVibiumUncheck handles the vibium:element.unset command.
// Clicks the checkbox only if it's currently checked.
func (r *Router) handleVibiumUncheck(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	checked, err := IsChecked(s, context, ep)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	if checked {
		if err := ClickAtCenter(s, context, info); err != nil {
			r.sendError(session, cmd.ID, err)
			return
		}
	}

	if selected, err := IsChecked(s, context, ep); err != nil || selected {
		r.sendError(session, cmd.ID, fmt.Errorf("could not unset checkbox; select another radio in its group to clear a radio"))
		return
	}
	r.sendSuccess(session, cmd.ID, map[string]interface{}{"unchecked": true})
}

// handleVibiumSelectOption handles the vibium:element.selectOption command.
// Sets the value of a <select> element and dispatches a change event.
func (r *Router) handleVibiumSelectOption(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)
	value, _ := cmd.Params["value"].(string)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	if _, err := resolveWithActionability(s, context, ep, SelectChecks); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	script, args := buildSelectOptionScript(ep, value)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("selectOption failed: %w", err))
		return
	}
	if val != "ok" {
		r.sendError(session, cmd.ID, fmt.Errorf("selectOption: %s", val))
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"selected": true})
}

// handleVibiumHover handles the vibium:element.hover command.
// Moves the mouse pointer to the element's center without clicking.
func (r *Router) handleVibiumHover(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, HoverChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := HoverAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"hovered": true})
}

// handleVibiumFocus handles the vibium:element.focus command.
// Runs element.focus() via JavaScript.
func (r *Router) handleVibiumFocus(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	if err := FocusElement(s, context, ep); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"focused": true})
}

// handleVibiumDragTo handles the vibium:element.dragTo command.
// Resolves source and target elements, then performs pointer drag.
func (r *Router) handleVibiumDragTo(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// Extract target params
	targetParams, ok := cmd.Params["target"].(map[string]interface{})
	if !ok {
		r.sendError(session, cmd.ID, fmt.Errorf("dragTo requires 'target' parameter"))
		return
	}
	targetEp := ExtractElementParams(targetParams)

	s := NewAPISession(r, session, context)
	srcInfo, err := resolveWithActionability(s, context, ep, HoverChecks)
	if err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("source: %w", err))
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	targetInfo, err := resolveWithActionability(s, context, targetEp, HoverChecks)
	if err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("target: %w", err))
		return
	}

	srcX, srcY := pointerTarget(srcInfo)
	dstX, dstY := pointerTarget(targetInfo)

	dragParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "mouse",
				"parameters": map[string]interface{}{
					"pointerType": "mouse",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": srcX, "y": srcY, "duration": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pause", "duration": 100},
					{"type": "pointerMove", "x": dstX, "y": dstY, "duration": 200},
					{"type": "pointerUp", "button": 0},
				},
			},
		},
	}

	if _, err := s.SendBidiCommand("input.performActions", dragParams); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"dragged": true})
}

// handleVibiumTap handles the vibium:element.tap command.
// Performs a touch tap at the element's center.
func (r *Router) handleVibiumTap(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}
	r.captureBeforeSnapshotAfterScroll(session, cmd.Params)
	if err := TapAtCenter(s, context, info); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"tapped": true})
}

// handleVibiumScrollIntoView handles the vibium:element.scrollIntoView command.
// Resolves the element (which auto-scrolls it into view).
func (r *Router) handleVibiumScrollIntoView(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	s := NewAPISession(r, session, context)
	if err := ScrollIntoView(s, context, ep); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"scrolled": true})
}

// handleVibiumDispatchEvent handles the vibium:element.dispatchEvent command.
// Dispatches a DOM event on the element via JavaScript.
func (r *Router) handleVibiumDispatchEvent(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)
	eventType, _ := cmd.Params["eventType"].(string)
	eventInit, _ := cmd.Params["eventInit"].(map[string]interface{})

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// Resolve element to confirm it exists
	if _, err := r.resolveElement(session, context, ep); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// Build event init JSON
	initJSON := "{}"
	if eventInit != nil {
		initBytes, _ := json.Marshal(eventInit)
		initJSON = string(initBytes)
	}

	// Build dispatch script
	script, args := buildDispatchEventScript(ep, eventType, initJSON)

	params := map[string]interface{}{
		"functionDeclaration": script,
		"target":              map[string]interface{}{"context": context},
		"arguments":           args,
		"awaitPromise":        false,
		"resultOwnership":     "root",
	}

	if _, err := r.sendInternalCommand(session, "script.callFunction", params); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"dispatched": true})
}

// handleVibiumElSetFiles handles the vibium:element.setFiles command.
// Sets files on an <input type="file"> element using BiDi input.setFiles.
func (r *Router) handleVibiumElSetFiles(session *BrowserSession, cmd bidiCommand) {
	ep := ExtractElementParams(cmd.Params)

	context, err := r.resolveContext(session, cmd.Params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// Extract files array
	filesRaw, ok := cmd.Params["files"]
	if !ok {
		r.sendError(session, cmd.ID, fmt.Errorf("el.setFiles requires 'files' parameter"))
		return
	}
	filesArr, ok := filesRaw.([]interface{})
	if !ok {
		r.sendError(session, cmd.ID, fmt.Errorf("el.setFiles: 'files' must be an array"))
		return
	}
	files := make([]string, len(filesArr))
	for i, f := range filesArr {
		s, ok := f.(string)
		if !ok {
			r.sendError(session, cmd.ID, fmt.Errorf("el.setFiles: each file must be a string"))
			return
		}
		files[i] = s
	}

	// Upload does the file-input check, path validation and the setFiles
	// call; going through it keeps this path and the CLI/MCP path one
	// implementation.
	if err := Upload(NewAPISession(r, session, context), context, ep, files, r.connectURL != ""); err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"set": true})
}

// --- Helper methods for interaction handlers ---

// clickAtCenter performs a mouse click at the center of an element.
func (r *Router) clickAtCenter(session *BrowserSession, context string, info *ElementInfo) error {
	return ClickAtCenter(NewAPISession(r, session, context), context, info)
}

// typeText types a string of text using keyboard events.
func (r *Router) typeText(session *BrowserSession, context, text string) error {
	return TypeText(NewAPISession(r, session, context), context, text)
}

// pressKey presses a key or key combo (e.g. "Enter", "Control+a").
func (r *Router) pressKey(session *BrowserSession, context, key string) error {
	return PressKey(NewAPISession(r, session, context), context, key)
}

// ---------------------------------------------------------------------------
// Exported standalone input primitives — usable from both proxy and MCP.
// ---------------------------------------------------------------------------

// pointerTarget returns the viewport coordinates for pointer actions on an
// element: the in-view center from the actionability script when present,
// else the bounding-box center (plain and forced resolutions). The box center
// sits outside the viewport for elements larger than twice the viewport, and
// out-of-bounds pointer coordinates are a WebDriver error (#340).
func pointerTarget(info *ElementInfo) (int, int) {
	if info.Point.X != 0 || info.Point.Y != 0 {
		return int(info.Point.X), int(info.Point.Y)
	}
	return int(info.Box.X + info.Box.Width/2), int(info.Box.Y + info.Box.Height/2)
}

// ClickAtCenter performs a mouse click at the center of an element.
func ClickAtCenter(s Session, context string, info *ElementInfo) error {
	x, y := pointerTarget(info)

	clickParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "mouse",
				"parameters": map[string]interface{}{
					"pointerType": "mouse",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": x, "y": y, "duration": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pointerUp", "button": 0},
				},
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", clickParams)
	return err
}

// DblClickAtCenter performs a double-click at the center of an element.
func DblClickAtCenter(s Session, context string, info *ElementInfo) error {
	x, y := pointerTarget(info)

	dblclickParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "mouse",
				"parameters": map[string]interface{}{
					"pointerType": "mouse",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": x, "y": y, "duration": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pointerUp", "button": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pointerUp", "button": 0},
				},
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", dblclickParams)
	return err
}

// TypeText types a string of text using keyboard events.
func TypeText(s Session, context, text string) error {
	keyActions := make([]map[string]interface{}, 0, len(text)*2)
	for _, char := range text {
		char = bidi.ConvertToKeyChar(char)
		keyActions = append(keyActions,
			map[string]interface{}{"type": "keyDown", "value": string(char)},
			map[string]interface{}{"type": "keyUp", "value": string(char)},
		)
	}

	typeParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type":    "key",
				"id":      "keyboard",
				"actions": keyActions,
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", typeParams)
	return err
}

// PressKey presses a key or key combo (e.g. "Enter", "Control+a").
func PressKey(s Session, context, key string) error {
	parts := strings.Split(key, "+")
	keyActions := make([]map[string]interface{}, 0)

	if len(parts) == 1 {
		resolved := bidi.ResolveKey(parts[0])
		keyActions = append(keyActions,
			map[string]interface{}{"type": "keyDown", "value": resolved},
			map[string]interface{}{"type": "keyUp", "value": resolved},
		)
	} else {
		for _, part := range parts[:len(parts)-1] {
			keyActions = append(keyActions, map[string]interface{}{
				"type":  "keyDown",
				"value": bidi.ResolveKey(strings.TrimSpace(part)),
			})
		}

		mainKey := bidi.ResolveKey(strings.TrimSpace(parts[len(parts)-1]))
		keyActions = append(keyActions,
			map[string]interface{}{"type": "keyDown", "value": mainKey},
			map[string]interface{}{"type": "keyUp", "value": mainKey},
		)

		for i := len(parts) - 2; i >= 0; i-- {
			keyActions = append(keyActions, map[string]interface{}{
				"type":  "keyUp",
				"value": bidi.ResolveKey(strings.TrimSpace(parts[i])),
			})
		}
	}

	params := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type":    "key",
				"id":      "keyboard",
				"actions": keyActions,
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", params)
	return err
}

// isChecked runs JS to check if an element is checked (for checkboxes/radios).
func (r *Router) isChecked(session *BrowserSession, context string, ep ElementParams) (bool, error) {
	return IsChecked(NewAPISession(r, session, context), context, ep)
}

// ---------------------------------------------------------------------------
// Exported standalone composite functions — usable from both proxy and MCP.
// ---------------------------------------------------------------------------

// Click resolves an element with actionability checks and clicks at its center.
func Click(s Session, context string, ep ElementParams) error {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return err
	}
	return ClickAtCenter(s, context, info)
}

// DblClick resolves an element with actionability checks and double-clicks at its center.
func DblClick(s Session, context string, ep ElementParams) error {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return err
	}
	return DblClickAtCenter(s, context, info)
}

// Hover resolves an element with actionability checks and moves the mouse to its center.
func Hover(s Session, context string, ep ElementParams) error {
	info, err := resolveWithActionability(s, context, ep, HoverChecks)
	if err != nil {
		return err
	}
	return HoverAtCenter(s, context, info)
}

// HoverAtCenter moves the mouse to the center of an element without clicking.
func HoverAtCenter(s Session, context string, info *ElementInfo) error {
	x, y := pointerTarget(info)

	hoverParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "mouse",
				"parameters": map[string]interface{}{
					"pointerType": "mouse",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": x, "y": y, "duration": 0},
				},
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", hoverParams)
	return err
}

// TapAtCenter performs a touch tap at the center of an element.
func TapAtCenter(s Session, context string, info *ElementInfo) error {
	x, y := pointerTarget(info)

	tapParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "touch",
				"parameters": map[string]interface{}{
					"pointerType": "touch",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": x, "y": y, "duration": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pointerUp", "button": 0},
				},
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", tapParams)
	return err
}

// Fill resolves an element with actionability checks and sets its value via
// JS, or types over a contenteditable's contents (fillEditable).
func Fill(s Session, context string, ep ElementParams, value string) error {
	if _, err := resolveWithActionability(s, context, ep, FillChecks); err != nil {
		return err
	}
	script, args := buildSetValueScript(ep, value)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		return err
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		return fmt.Errorf("fill failed: %w", err)
	}
	if val == "contenteditable" {
		return fillEditable(s, context, ep, value)
	}
	if val != "ok" {
		return fmt.Errorf("fill: %s", val)
	}
	return nil
}

// editableTextJS defines editableText: an element's text without an editor's
// placeholder, a non-editable node laid out over the text. A non-editable
// chip in the text, such as a mention, still counts.
const editableTextJS = `const editableText = (n) => {
	let t = '';
	const w = n.ownerDocument.createTreeWalker(n, NodeFilter.SHOW_TEXT);
	for (let x; (x = w.nextNode());) {
		const f = x.parentElement && x.parentElement.closest('[contenteditable="false"]');
		const cs = f && n.contains(f) && f.ownerDocument.defaultView.getComputedStyle(f);
		if (!cs || (cs.position !== 'absolute' && cs.position !== 'fixed' && cs.pointerEvents !== 'none')) t += x.data;
	}
	return t;
};`

// fillEditable replaces a contenteditable's text the way a user does: select
// its contents and type over them with real keys, so the page sees
// beforeinput and input and an editor that keeps its own model updates it.
func fillEditable(s Session, context string, ep ElementParams, value string) error {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	// A Tab key moves focus out of the editor in Chrome, so the rest of the
	// value would land in the next field.
	if strings.Contains(value, "\t") {
		return fmt.Errorf("a contenteditable can't be filled with a tab")
	}
	script, args := buildElActionScript(ep,
		[]string{"value"},
		[]map[string]interface{}{{"type": "string", "value": value}},
		`
			let host = el;
			while (host.parentElement && host.parentElement.isContentEditable) host = host.parentElement;
			if (el.ownerDocument.designMode === 'on') host = el.ownerDocument.body;
			host.focus();
			if (host.getRootNode().activeElement !== host) {
				return 'focus did not stay on the element, so nothing was typed';
			}
			// Backspace in an empty block merges it into the one before. Editors
			// mark an empty block with a zero-width character.
			`+editableTextJS+`
			const current = editableText(el).replace(/[\u200B\uFEFF]/g, '').replace(/\u00A0/g, ' ');
			const blank = current.replace(/[\t\n\r\f ]/g, '') === '' &&
				!el.querySelector('img, video, audio, iframe, canvas, svg, object, embed, input, select, textarea');
			if (value === '' && blank) return 'empty';
			const r = el.ownerDocument.createRange();
			r.selectNodeContents(el);
			const sel = el.ownerDocument.getSelection();
			sel.removeAllRanges();
			sel.addRange(r);
			// Typing can change what the locator matches, so the read-back after
			// it uses this element rather than finding it again.
			const path = [];
			for (let n = el; n !== host; n = n.parentNode) path.unshift([...n.parentNode.childNodes].indexOf(n));
			window[Symbol.for('vibium.fillTarget')] = { el, host, path };
			return 'ok:' + JSON.stringify(current);
		`)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		return err
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		return err
	}
	if val == "empty" {
		return nil
	}
	if !strings.HasPrefix(val, "ok:") {
		return fmt.Errorf("%s", val)
	}
	var before string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(val, "ok:")), &before); err != nil {
		return err
	}
	if value == "" {
		err = PressKey(s, context, "Backspace")
	} else {
		// A newline is a line break, as in a textarea: a bare Enter submits
		// many composers.
		for i, line := range strings.Split(value, "\n") {
			if i > 0 {
				if err = PressKey(s, context, "Shift+Enter"); err != nil {
					break
				}
			}
			if line != "" {
				if err = TypeText(s, context, line); err != nil {
					break
				}
			}
		}
	}
	got, readErr := filledText(s, context)
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	// A <br> leaves no character in textContent but a plaintext-only editor's
	// line break does, so compare without line breaks.
	norm := strings.NewReplacer("\n", "", "\u00a0", " ", "\u200b", "", "\ufeff", "")
	want, old, after := norm.Replace(value), norm.Replace(before), norm.Replace(got.Text)
	if after == want {
		return nil
	}
	if !got.Focused {
		return fmt.Errorf("focus left the element while typing; it holds %q", after)
	}
	if after == old {
		return fmt.Errorf("contenteditable did not change; it holds %q", after)
	}
	// Only the old text right beside the new counts, so a page that reformats
	// the typed text still passes.
	bare := func(t string) string { return strings.Join(strings.Fields(t), "") }
	b, w := bare(after), bare(want)
	if k := bare(old); k != "" && (strings.Contains(b, k+w) || strings.Contains(b, w+k)) {
		return fmt.Errorf("contenteditable kept its old text; it holds %q", after)
	}
	if b != w && strings.HasPrefix(w, b) {
		return fmt.Errorf("contenteditable took only part of the value; it holds %q", after)
	}
	// The node at the old position may be another block, so only an exact
	// match proves the edit.
	if got.Replaced {
		return fmt.Errorf("the element was replaced while typing; it holds %q", after)
	}
	// A page may reformat the text (case, punctuation, markdown), but the
	// letters and digits must survive in order.
	if alnum(after) != alnum(want) {
		return fmt.Errorf("contenteditable holds %q, not the value", after)
	}
	return nil
}

func alnum(t string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, t)
}

type filledResult struct {
	Text     string `json:"text"`
	Focused  bool   `json:"focused"`
	Replaced bool   `json:"replaced"`
}

// filledText reads back the element fillEditable pinned, and unpins it.
func filledText(s Session, context string) (filledResult, error) {
	resp, err := CallScript(s, context, `() => {
		`+editableTextJS+`
		const key = Symbol.for('vibium.fillTarget');
		const pin = window[key];
		delete window[key];
		if (!pin || !pin.host.isConnected) return 'the element was removed while typing';
		// An editor that re-renders its blocks replaces the element: read the
		// node now in its place.
		let el = pin.el;
		const replaced = !el.isConnected;
		if (replaced) {
			el = pin.host;
			for (const i of pin.path) el = el && el.childNodes[i];
			if (!el || el.nodeType !== 1) return 'the element was replaced while typing, so the result could not be checked';
		}
		return JSON.stringify({
			text: editableText(el),
			focused: pin.host.getRootNode().activeElement === pin.host,
			replaced,
		});
	}`, []map[string]interface{}{})
	if err != nil {
		return filledResult{}, err
	}
	raw, err := parseScriptResult(resp)
	if err != nil {
		return filledResult{}, err
	}
	var r filledResult
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return filledResult{}, fmt.Errorf("%s", raw)
	}
	return r, nil
}

// Caret modes reported by caretToEnd. Anything else means the caret is placed.
const (
	// caretModeSegmented prefixes a date/time control: the value is a set of
	// segments rather than text, so there is nothing to append to.
	caretModeSegmented = "segmented"
	// caretModeNoCaret means the caret could not be placed at all.
	caretModeNoCaret = "nocaret"
)

// caretToEnd moves the caret past the element's existing content, ignoring
// elements that cannot carry one.
//
// TypeInto, PressOn and their router twins focus by clicking the element's
// center, and a click in a text field puts the caret at the character nearest
// that x-coordinate — a fixed fraction of the field's width, independent of
// how much text is there. A value long enough to reach that point got new
// text spliced into its middle, and which character a press acted on
// depended on CSS width, font metrics and engine (#488). Collapsing the
// caret to the end afterwards restores the documented "appends to existing
// content" contract.
func caretToEnd(s Session, context string, ep ElementParams) (string, error) {
	script, args := buildElActionScript(ep, nil, nil, `
			// setSelectionRange exists on every HTMLInputElement but throws on
			// types that do not support selection, so its presence is not a
			// test for one. These two lists name the types that reach that
			// throw and still hold something a caller can edit.
			const appendable = ['number', 'email'];
			const segmented = ['date', 'time', 'month', 'week', 'datetime-local'];
			const tag = el.tagName ? el.tagName.toLowerCase() : '';
			const inputType = tag === 'input' ? String(el.type || '').toLowerCase() : '';
			if (segmented.indexOf(inputType) !== -1) {
				return 'segmented:' + inputType;
			}
			const n = el.value !== undefined && el.value !== null ? String(el.value).length : null;
			if (n !== null && typeof el.setSelectionRange === 'function') {
				try {
					el.setSelectionRange(n, n);
				} catch (e) {
					// No selection API on this type. The same element does have
					// one while its type is text, and the value survives the
					// round trip, so borrow it: the caret placed as text is
					// still there when the type is restored. Keeping real key
					// events is what this buys over writing the value directly,
					// and maxlength and readonly keep working by themselves.
					// Everything else that throws here — checkbox, color, file,
					// the buttons — has no text to put a caret in front of, so
					// it is left exactly as it was.
					if (appendable.indexOf(inputType) !== -1) {
						try {
							el.type = 'text';
							el.setSelectionRange(n, n);
							el.type = inputType;
						} catch (e2) {
							return 'nocaret';
						}
					}
				}
			} else if (el.isContentEditable) {
				const r = document.createRange();
				r.selectNodeContents(el);
				r.collapse(false);
				const sel = window.getSelection();
				sel.removeAllRanges();
				sel.addRange(r);
			}
			return 'caret';
		`)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		return "", err
	}
	return parseScriptResult(resp)
}

// typeIntoFocused types into an element that has already been focused, refusing
// the cases where appending is not defined rather than typing into them blind.
func typeIntoFocused(s Session, context string, ep ElementParams, text string) error {
	mode, err := caretToEnd(s, context, ep)
	if err != nil {
		return err
	}
	if strings.HasPrefix(mode, caretModeSegmented+":") {
		return fmt.Errorf("type: input[type=%s] holds segments rather than text, so there is nothing to append to; use fill to set it",
			strings.TrimPrefix(mode, caretModeSegmented+":"))
	}
	if mode == caretModeNoCaret {
		return fmt.Errorf("type: this element cannot hold a caret, so typing would land at an arbitrary position; use fill to set it")
	}
	return TypeText(s, context, text)
}

// TypeInto resolves an element with actionability checks, clicks to focus, and types text.
func TypeInto(s Session, context string, ep ElementParams, text string) error {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return err
	}
	if err := ClickAtCenter(s, context, info); err != nil {
		return err
	}
	return typeIntoFocused(s, context, ep, text)
}

// PressOn resolves an element with actionability checks, clicks to focus, and presses a key.
func PressOn(s Session, context string, ep ElementParams, key string) error {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return err
	}
	if err := ClickAtCenter(s, context, info); err != nil {
		return err
	}
	if _, err := caretToEnd(s, context, ep); err != nil {
		return err
	}
	return PressKey(s, context, key)
}

// Check resolves a checkbox with actionability checks and clicks it only if not already checked.
func Check(s Session, context string, ep ElementParams) (bool, error) {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return false, err
	}
	checked, err := IsChecked(s, context, ep)
	if err != nil {
		return false, err
	}
	if !checked {
		if err := ClickAtCenter(s, context, info); err != nil {
			return false, err
		}
		return true, nil // was toggled
	}
	return false, nil // already checked
}

// Uncheck resolves a checkbox with actionability checks and clicks it only if currently checked.
func Uncheck(s Session, context string, ep ElementParams) (bool, error) {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return false, err
	}
	checked, err := IsChecked(s, context, ep)
	if err != nil {
		return false, err
	}
	if checked {
		if err := ClickAtCenter(s, context, info); err != nil {
			return false, err
		}
		if selected, err := IsChecked(s, context, ep); err != nil || selected {
			return false, fmt.Errorf("could not unset checkbox; select another radio in its group to clear a radio")
		}
		return true, nil // was toggled
	}
	return false, nil // already unchecked
}

// IsChecked checks if a checkbox/radio element is checked.
func IsChecked(s Session, context string, ep ElementParams) (bool, error) {
	script, args := buildIsCheckedScript(ep)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		return false, err
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		return false, err
	}
	// check/uncheck all resolve state through here, so gating the script covers
	// every entry point rather than each of the four separately.
	if val != "true" && val != "false" {
		return false, fmt.Errorf("%s", val)
	}
	return val == "true", nil
}

// SelectOption resolves a select element with actionability checks and sets its value.
func SelectOption(s Session, context string, ep ElementParams, value string) error {
	if _, err := resolveWithActionability(s, context, ep, SelectChecks); err != nil {
		return err
	}
	script, args := buildSelectOptionScript(ep, value)
	resp, err := CallScript(s, context, script, args)
	if err != nil {
		return err
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		return fmt.Errorf("selectOption failed: %w", err)
	}
	if val != "ok" {
		return fmt.Errorf("selectOption: %s", val)
	}
	return nil
}

// FocusElement resolves an element and focuses it via JS.
func FocusElement(s Session, context string, ep ElementParams) error {
	if _, err := ResolveElement(s, context, ep); err != nil {
		return err
	}
	script, args := buildFocusScript(ep)
	_, err := CallScript(s, context, script, args)
	return err
}

// ScrollIntoView resolves an element with stability check, which auto-scrolls it into view.
func ScrollIntoView(s Session, context string, ep ElementParams) error {
	_, err := resolveWithActionability(s, context, ep, ScrollChecks)
	return err
}

// Tap resolves an element with actionability checks and performs a touch tap at its center.
func Tap(s Session, context string, ep ElementParams) error {
	info, err := resolveWithActionability(s, context, ep, ClickChecks)
	if err != nil {
		return err
	}
	return TapAtCenter(s, context, info)
}

// DragTo resolves source and target elements with actionability checks and drags from one to the other.
func DragTo(s Session, context string, source, target ElementParams) error {
	srcInfo, err := resolveWithActionability(s, context, source, HoverChecks)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	targetInfo, err := resolveWithActionability(s, context, target, HoverChecks)
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}

	srcX, srcY := pointerTarget(srcInfo)
	dstX, dstY := pointerTarget(targetInfo)

	dragParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "pointer",
				"id":   "mouse",
				"parameters": map[string]interface{}{
					"pointerType": "mouse",
				},
				"actions": []map[string]interface{}{
					{"type": "pointerMove", "x": srcX, "y": srcY, "duration": 0},
					{"type": "pointerDown", "button": 0},
					{"type": "pause", "duration": 100},
					{"type": "pointerMove", "x": dstX, "y": dstY, "duration": 200},
					{"type": "pointerUp", "button": 0},
				},
			},
		},
	}

	_, err = s.SendBidiCommand("input.performActions", dragParams)
	return err
}

// ScrollWheel performs a mouse wheel scroll at the given coordinates.
func ScrollWheel(s Session, context string, x, y, deltaX, deltaY int) error {
	scrollParams := map[string]interface{}{
		"context": context,
		"actions": []map[string]interface{}{
			{
				"type": "wheel",
				"id":   "wheel",
				"actions": []map[string]interface{}{
					{
						"type":   "scroll",
						"x":      x,
						"y":      y,
						"deltaX": deltaX,
						"deltaY": deltaY,
					},
				},
			},
		},
	}

	_, err := s.SendBidiCommand("input.performActions", scrollParams)
	return err
}

// DirectionalScroll scrolls the active context by the given deltas, picking
// the mechanism that actually moves the intended document (#511).
//
// A synthesized wheel is dispatched in top-level viewport coordinates, so in a
// subframe the (x, y) taken from the frame's own viewport center lands on the
// page behind the frame: Chrome scrolls the wrong document, Firefox drops the
// event, and the frame never moves. Inside a subframe we therefore scroll
// programmatically in the frame's own context, which is coordinate-free and
// cannot touch the parent.
//
// At the top level the wheel is kept — a page may drive behaviour off real
// wheel events — but verified rather than assumed: the first wheel after a
// navigation arrives before the new document can be hit-tested and is dropped,
// while the command still reports success. When the offset did not move we
// fall back to a programmatic scroll, so "scrolled" means it scrolled.
func DirectionalScroll(s Session, context string, x, y, deltaX, deltaY int) error {
	if inSubframe(s, context) {
		return scrollContextBy(s, context, deltaX, deltaY)
	}

	beforeY, beforeX, haveBefore := documentScrollOffset(s, context)
	if err := ScrollWheel(s, context, x, y, deltaX, deltaY); err != nil {
		return err
	}
	if haveBefore {
		afterY, afterX, ok := documentScrollOffset(s, context)
		if ok && afterX == beforeX && afterY == beforeY {
			return scrollContextBy(s, context, deltaX, deltaY)
		}
	}
	return nil
}

// inSubframe reports whether the context is a nested browsing context. The
// reference comparison never touches a cross-origin property, so it does not
// throw; on any error we assume top-level and keep the wheel path.
func inSubframe(s Session, context string) bool {
	resp, err := CallScript(s, context, `() => String(window !== window.top)`, []map[string]interface{}{})
	if err != nil {
		return false
	}
	val, err := parseScriptResult(resp)
	return err == nil && val == "true"
}

// documentScrollOffset returns the active context's scroll offsets (top, left).
func documentScrollOffset(s Session, context string) (top, left int, ok bool) {
	resp, err := CallScript(s, context,
		`() => { const e = document.scrollingElement || document.documentElement;
			return JSON.stringify({ top: Math.round(e.scrollTop), left: Math.round(e.scrollLeft) }); }`,
		[]map[string]interface{}{})
	if err != nil {
		return 0, 0, false
	}
	val, err := parseScriptResult(resp)
	if err != nil {
		return 0, 0, false
	}
	var off struct {
		Top  int `json:"top"`
		Left int `json:"left"`
	}
	if err := json.Unmarshal([]byte(val), &off); err != nil {
		return 0, 0, false
	}
	return off.Top, off.Left, true
}

// scrollContextBy scrolls the active context's own window by the given deltas.
func scrollContextBy(s Session, context string, deltaX, deltaY int) error {
	_, err := CallScript(s, context,
		`(dx, dy) => { window.scrollBy(dx, dy); return 'ok'; }`,
		[]map[string]interface{}{
			{"type": "number", "value": deltaX},
			{"type": "number", "value": deltaY},
		})
	return err
}

// --- Script builders for JS-based interactions ---

// buildIsCheckedScript builds a JS function to check if an element is checked.
func buildIsCheckedScript(ep ElementParams) (string, []map[string]interface{}) {
	return buildElActionScript(ep, nil, nil, `
			const t = el.tagName === 'INPUT' ? (el.type || '').toLowerCase() : '';
			const ariaRole = (el.getAttribute('role') || '').toLowerCase();
			if (t !== 'checkbox' && t !== 'radio' &&
				ariaRole !== 'checkbox' && ariaRole !== 'radio' && ariaRole !== 'switch') {
				return 'not a checkbox or radio element';
			}
			if (t === '') return el.getAttribute('aria-checked') === 'true' ? 'true' : 'false';
			return el.checked ? 'true' : 'false';
		`)
}

// buildSelectOptionScript builds a JS function to set a select element's value.
func buildSelectOptionScript(ep ElementParams, value string) (string, []map[string]interface{}) {
	return buildElActionScript(ep,
		[]string{"value"},
		[]map[string]interface{}{{"type": "string", "value": value}},
		`
			if (el.tagName !== 'SELECT') return 'not a <select> element';
			// Match by option value, then fall back to the visible label/text so
			// passing "California" (for <option value="CA">California</option>)
			// works. Without this, an unmatched value silently no-ops (issue #140).
			const opts = Array.from(el.options || []);
			const match = opts.find(o => o.value === value)
				|| opts.find(o => ((o.label || o.text || '').trim() === value));
			if (!match) return 'no <option> matches "' + value + '"';
			el.value = match.value;
			el.dispatchEvent(new Event('input', { bubbles: true }));
			el.dispatchEvent(new Event('change', { bubbles: true }));
			return 'ok';
		`)
}

// buildSetValueScript builds a JS function to set an element's value and dispatch events.
// buildElActionScript wraps an action body in the same element-resolution
// prologue the state builders use, so an element found semantically (role/text/
// label/...) resolves here too. Without it these builders did a CSS-only
// querySelector(selector), and selector is "" for a semantic find — issue #108.
//
// body runs with `el` bound and returns a string; extraNames/extraArgs append
// parameters after the resolution ones.
func buildElActionScript(ep ElementParams, extraNames []string, extraArgs []map[string]interface{}, body string) (string, []map[string]interface{}) {
	joined := ""
	for _, n := range extraNames {
		joined += ", " + n
	}

	if hasSemantic(ep) {
		args := append(buildElSemanticArgs(ep), extraArgs...)
		script := fmt.Sprintf(`
		(scope, selector, role, text, label, placeholder, alt, title, testid, xpath, index, hasIndex%s) => {
			`+PierceQueryJS()+`
			const root = scope ? pierceQuery(document, scope) : document;
			if (!root) return 'element not found';
		`+semanticMatchesHelper()+`
			const found = collectMatches(root, selector, role, text, label, placeholder, alt, title, testid, xpath);
			let el;
			if (hasIndex) {
				el = found[index];
			} else {
				el = pickBest(found, text);
			}
			if (!el) return 'element not found';
			%s
		}
	`, joined, body)
		return script, args
	}

	args := append(buildElBaseArgs(ep), extraArgs...)
	script := fmt.Sprintf(`
		(scope, selector, index, hasIndex%s) => {
			`+PierceQueryJS()+`
			const root = scope ? pierceQuery(document, scope) : document;
			if (!root) return 'element not found';
			let el;
			if (hasIndex) {
				el = pierceQueryAll(root, selector)[index];
			} else {
				el = pierceQuery(root, selector);
			}
			if (!el) return 'element not found';
			%s
		}
	`, joined, body)
	return script, args
}

func buildSetValueScript(ep ElementParams, value string) (string, []map[string]interface{}) {
	return buildElActionScript(ep,
		[]string{"value"},
		[]map[string]interface{}{{"type": "string", "value": value}},
		`
			el.focus();
			// On a contenteditable, assigning value only adds an expando, so the
			// caller types instead. Form controls inside an editable region and
			// page-defined value setters keep the setter; <li>'s built-in one doesn't.
			const control = el instanceof window.HTMLInputElement || el instanceof window.HTMLTextAreaElement ||
				el instanceof window.HTMLSelectElement;
			let owner = el, valueDesc;
			while (owner && !(valueDesc = Object.getOwnPropertyDescriptor(owner, 'value'))) owner = Object.getPrototypeOf(owner);
			const ownValue = !!(valueDesc && valueDesc.set) && (owner === el ||
				!/\[native code\]/.test(Function.prototype.toString.call(valueDesc.set)));
			if (el.isContentEditable && !control && !ownValue) {
				return 'contenteditable';
			}
			// Pick the native value setter for the element's ACTUAL type. Calling
			// the HTMLInputElement setter on a <textarea> throws "Illegal
			// invocation" because the setter validates its receiver (issue #117).
			const proto = (el instanceof window.HTMLTextAreaElement)
				? window.HTMLTextAreaElement.prototype
				: (el instanceof window.HTMLInputElement)
					? window.HTMLInputElement.prototype
					: null;
			const nativeSetter = proto
				? Object.getOwnPropertyDescriptor(proto, 'value')?.set
				: null;
			if (nativeSetter) {
				nativeSetter.call(el, value);
			} else {
				el.value = value;
			}
			// Assigning through the value setter runs the input type's value
			// sanitization algorithm, which discards a string it cannot parse
			// without throwing: number and the date family fall back to "",
			// range and color to a substitute value (issue #530). Report that
			// as an error instead of 'ok' so the caller learns the field never
			// took the value.
			//
			// Only wholesale rejection is an error. Sanitization also
			// normalizes accepted values (range clamps and snaps, color
			// lowercases and resolves CSS colors, text strips line breaks), so
			// the value is not compared back byte-for-byte; each family is
			// asked only whether its input was parseable at all. range uses
			// the HTML valid-floating-point-number grammar (no whitespace, no
			// leading +, no Infinity — measured on both engines); color asks
			// the browser's own CSS parser, since engines accept named and
			// functional colors. The empty string is exempt: clear writes ""
			// through this same builder, and fill "" means clear (#187).
			if (value !== '' && el instanceof window.HTMLInputElement) {
				const t = el.type;
				let rejected = false;
				if (['number', 'date', 'time', 'month', 'week', 'datetime-local'].indexOf(t) !== -1) {
					rejected = el.value === '';
				} else if (t === 'range') {
					rejected = !/^-?(\d+(\.\d+)?|\.\d+)([eE][+-]?\d+)?$/.test(value);
				} else if (t === 'color') {
					rejected = !(window.CSS && CSS.supports('color', value));
				}
				if (rejected) {
					return 'input[type=' + t + '] did not accept ' + JSON.stringify(value) +
						'; the field holds ' + JSON.stringify(el.value);
				}
			}
			el.dispatchEvent(new Event('input', { bubbles: true }));
			el.dispatchEvent(new Event('change', { bubbles: true }));
			return 'ok';
		`)
}

// buildFocusScript builds a JS function to focus an element.
func buildFocusScript(ep ElementParams) (string, []map[string]interface{}) {
	return buildElActionScript(ep, nil, nil, `
			el.focus();
			return 'ok';
		`)
}

// buildDispatchEventScript builds a JS function to dispatch an event on an element.
func buildDispatchEventScript(ep ElementParams, eventType, initJSON string) (string, []map[string]interface{}) {
	return buildElActionScript(ep,
		[]string{"eventType", "initJSON"},
		[]map[string]interface{}{
			{"type": "string", "value": eventType},
			{"type": "string", "value": initJSON},
		},
		`
			const init = JSON.parse(initJSON);
			el.dispatchEvent(new Event(eventType, init));
			return 'ok';
		`)
}
