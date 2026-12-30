"""Sync Page wrapper."""

from __future__ import annotations

from ..check import CheckResult, send_check
from ..speech import ListenResult, SayResult, SAY_TIMEOUT, SYNC_SLACK, listen_timeout
from ..run import RunResult
from ..async_api.download import PATH_TIMEOUT

import shutil
import warnings
from .._locator import ImageInput
from typing import Any, Callable, Dict, List, Optional, Tuple, Union, TYPE_CHECKING

from .._types import A11yNode
from .element import Element
from .clock import Clock
from .route import Route

if TYPE_CHECKING:
    from .._sync_base import _EventLoopThread
    from ..async_api.page import Page as AsyncPage
    from .context import BrowserContext as BrowserContextType


class Keyboard:
    """Sync keyboard input."""

    def __init__(self, async_keyboard: Any, loop_thread: _EventLoopThread) -> None:
        self._async = async_keyboard
        self._loop = loop_thread

    def press(self, key: str) -> None:
        """Press and release a key. Supports combos like "Control+a"."""
        self._loop.run(self._async.press(key))

    def down(self, key: str) -> None:
        """Press a key down (without releasing)."""
        self._loop.run(self._async.down(key))

    def up(self, key: str) -> None:
        """Release a key."""
        self._loop.run(self._async.up(key))

    def type(self, text: str) -> None:
        """Type a string of text character by character."""
        self._loop.run(self._async.type(text))


class Mouse:
    """Sync mouse input."""

    def __init__(self, async_mouse: Any, loop_thread: _EventLoopThread) -> None:
        self._async = async_mouse
        self._loop = loop_thread

    def click(self, x: float, y: float) -> None:
        """Click at (x, y) coordinates."""
        self._loop.run(self._async.click(x, y))

    def move(self, x: float, y: float) -> None:
        """Move mouse to (x, y) coordinates."""
        self._loop.run(self._async.move(x, y))

    def down(self) -> None:
        """Press mouse button down."""
        self._loop.run(self._async.down())

    def up(self) -> None:
        """Release mouse button."""
        self._loop.run(self._async.up())

    def wheel(self, delta_x: float, delta_y: float) -> None:
        """Scroll the mouse wheel at the current pointer position."""
        self._loop.run(self._async.wheel(delta_x, delta_y))


class Touch:
    """Sync touch input."""

    def __init__(self, async_touch: Any, loop_thread: _EventLoopThread) -> None:
        self._async = async_touch
        self._loop = loop_thread

    def tap(self, x: float, y: float) -> None:
        """Tap at (x, y) coordinates."""
        self._loop.run(self._async.tap(x, y))

    def swipe(
        self,
        x1: Union[float, str],
        y1: Optional[float] = None,
        x2: Optional[float] = None,
        y2: Optional[float] = None,
        duration_ms: Optional[int] = None,
        *,
        from_: Union[str, Tuple[float, float], None] = None,
        distance: Optional[float] = None,
        speed: Union[str, float, None] = None,
        hold_ms: Optional[int] = None,
    ) -> None:
        self._loop.run(self._async.swipe(
            x1, y1, x2, y2, duration_ms,
            from_=from_, distance=distance, speed=speed, hold_ms=hold_ms,
        ))

    def long_press(self, x: float, y: float, duration_ms: Optional[int] = None) -> None:
        self._loop.run(self._async.long_press(x, y, duration_ms))


class Page:
    """Synchronous wrapper for async Page."""

    def __init__(self, async_page: AsyncPage, loop_thread: _EventLoopThread) -> None:
        self._async = async_page
        self._loop = loop_thread

        self._keyboard = Keyboard(async_page.keyboard, loop_thread)
        self._mouse = Mouse(async_page.mouse, loop_thread)
        self._touch = Touch(async_page.touch, loop_thread)
        self._clock = Clock(async_page.clock, loop_thread)

        # Sync event state
        self._console_messages: List[Dict[str, str]] = []
        self._errors: List[Dict[str, str]] = []
        self._cached_context: Optional[BrowserContextType] = None


    @property
    def keyboard(self) -> Keyboard:
        """Page-level keyboard input."""
        return self._keyboard

    @property
    def mouse(self) -> Mouse:
        """Page-level mouse input."""
        return self._mouse

    @property
    def touch(self) -> Touch:
        """Page-level touch input."""
        return self._touch

    @property
    def clock(self) -> Clock:
        """Page-level clock control for faking timers and Date."""
        return self._clock

    def __repr__(self) -> str:
        try:
            url = self.url()
            title = self.title()
            return f"Page(url='{url}', title='{title}')"
        except Exception:
            return f"Page(context='{self._async.id}')"

    @property
    def id(self) -> str:
        """The browsing context ID for this page."""
        return self._async.id

    @property
    def context(self) -> BrowserContextType:
        """The parent BrowserContext that owns this page."""
        if self._cached_context is None:
            from .context import BrowserContext
            self._cached_context = BrowserContext(self._async.context, self._loop)
        return self._cached_context

    # --- Navigation ---

    def __call__(self, goal: str, *, base_url: Optional[str] = None, provider: Optional[str] = None, model: Optional[str] = None, ai_base_url: Optional[str] = None, reasoning_effort: Optional[str] = None) -> RunResult:
        return self.run(goal, base_url=base_url, provider=provider, model=model, ai_base_url=ai_base_url, reasoning_effort=reasoning_effort)

    def run(self, goal: str, *, base_url: Optional[str] = None, provider: Optional[str] = None, model: Optional[str] = None, ai_base_url: Optional[str] = None, reasoning_effort: Optional[str] = None) -> RunResult:
        """Accomplish a live goal; the existing runtime owns the model loop."""
        return self._loop.run(self._async.run(goal, base_url=base_url, provider=provider, model=model, ai_base_url=ai_base_url, reasoning_effort=reasoning_effort), timeout=210)

    def check(self, claim: str, *, record: Optional[str] = None, base_url: Optional[str] = None, provider: Optional[str] = None, model: Optional[str] = None, ai_base_url: Optional[str] = None, reasoning_effort: Optional[str] = None) -> CheckResult:
        """Independently verify live behavior, or inspect a read-only archive."""
        return self._loop.run(self._async.check(claim, record=record, base_url=base_url, provider=provider, model=model, ai_base_url=ai_base_url, reasoning_effort=reasoning_effort), timeout=210)

    def say(self, text: str, *, file: Optional[str] = None, target: Optional[str] = None, provider: Optional[str] = None, model: Optional[str] = None, voice: Optional[str] = None, language: Optional[str] = None, speed: Optional[float] = None, cache: bool = True, cache_dir: Optional[str] = None) -> SayResult:
        """Speak text into this page's microphone, or into the device."""
        return self._loop.run(self._async.say(text, file=file, target=target, provider=provider, model=model, voice=voice, language=language, speed=speed, cache=cache, cache_dir=cache_dir), timeout=SAY_TIMEOUT + SYNC_SLACK)

    def listen(self, *, target: Optional[str] = None, provider: Optional[str] = None, model: Optional[str] = None, language: Optional[str] = None, silence: Optional[int] = None, timeout: Optional[int] = None, duration: Optional[int] = None, allow_silence: bool = False, path: Optional[str] = None, transcribe: bool = True) -> ListenResult:
        """Hear what this page, or the device, plays, and return its words."""
        return self._loop.run(self._async.listen(target=target, provider=provider, model=model, language=language, silence=silence, timeout=timeout, duration=duration, allow_silence=allow_silence, path=path, transcribe=transcribe), timeout=listen_timeout(timeout, duration) + SYNC_SLACK)


    def go(self, url: str) -> None:
        self._loop.run(self._async.go(url))

    def back(self) -> None:
        """Navigate back in history."""
        self._loop.run(self._async.back())

    def forward(self) -> None:
        """Navigate forward in history."""
        self._loop.run(self._async.forward())

    def reload(self) -> None:
        """Reload the page."""
        self._loop.run(self._async.reload())

    # --- Info ---

    def url(self) -> str:
        """Get the current page URL."""
        return self._loop.run(self._async.url())

    def title(self) -> str:
        """Get the current page title."""
        return self._loop.run(self._async.title())

    def content(self) -> str:
        """Get the full HTML content of the page."""
        return self._loop.run(self._async.content())

    # --- Finding ---

    def find(
        self,
        selector: Optional[str] = None,
        /,
        *,
        description: Optional[str] = None,
        image: Optional[ImageInput] = None,
        css: Optional[str] = None,
        tag: Optional[str] = None,
        name: Optional[str] = None,
        role: Optional[str] = None,
        text: Optional[str] = None,
        label: Optional[str] = None,
        placeholder: Optional[str] = None,
        alt: Optional[str] = None,
        title: Optional[str] = None,
        testid: Optional[str] = None,
        xpath: Optional[str] = None,
        near: Optional[str] = None,
        strategy: Optional[str] = None,
        details: Optional[bool] = None,
        provider: Optional[str] = None,
        model: Optional[str] = None,
        ai_base_url: Optional[str] = None,
        reasoning_effort: Optional[str] = None,
        timeout: Optional[int] = None,
    ) -> Element:
        """Find an element; see the async page.find for the forms."""
        async_el = self._loop.run(self._async.find(
            selector, description=description, image=image, css=css, tag=tag, name=name, role=role, text=text, label=label,
            placeholder=placeholder, alt=alt, title=title, testid=testid, xpath=xpath, near=near,
            strategy=strategy, details=details, provider=provider, model=model,
            ai_base_url=ai_base_url, reasoning_effort=reasoning_effort, timeout=timeout,
        ))
        return Element(async_el, self._loop)

    def find_all(
        self,
        selector: Optional[str] = None,
        /,
        *,
        description: Optional[str] = None,
        image: Optional[ImageInput] = None,
        css: Optional[str] = None,
        tag: Optional[str] = None,
        name: Optional[str] = None,
        role: Optional[str] = None,
        text: Optional[str] = None,
        label: Optional[str] = None,
        placeholder: Optional[str] = None,
        alt: Optional[str] = None,
        title: Optional[str] = None,
        testid: Optional[str] = None,
        xpath: Optional[str] = None,
        near: Optional[str] = None,
        strategy: Optional[str] = None,
        details: Optional[bool] = None,
        provider: Optional[str] = None,
        model: Optional[str] = None,
        ai_base_url: Optional[str] = None,
        reasoning_effort: Optional[str] = None,
        timeout: Optional[int] = None,
    ) -> List[Element]:
        """Find all matching elements; see the async page.find_all."""
        async_els = self._loop.run(self._async.find_all(
            selector, description=description, image=image, css=css, tag=tag, name=name, role=role, text=text, label=label,
            placeholder=placeholder, alt=alt, title=title, testid=testid, xpath=xpath, near=near,
            strategy=strategy, details=details, provider=provider, model=model,
            ai_base_url=ai_base_url, reasoning_effort=reasoning_effort, timeout=timeout,
        ))
        return [Element(e, self._loop) for e in async_els]

    # --- Waiting ---

    @property
    def capture(self) -> _SyncCaptureNamespace:
        """Capture namespace — set up a listener before performing an action."""
        return _SyncCaptureNamespace(self)

    @property
    def wait_until(self) -> _SyncWaitUntilNamespace:
        """Deprecated alias — use wait_for_function / wait_for_url / wait_for_load."""
        warnings.warn(
            "wait_until is deprecated; use wait_for_function, wait_for_url, or wait_for_load",
            DeprecationWarning,
            stacklevel=2,
        )
        return _SyncWaitUntilNamespace(self)

    def wait_for_function(self, fn: str, timeout: Optional[int] = None) -> Any:
        """Wait until a function returns a truthy value."""
        return self._loop.run(self._async._wait_for_function(fn, timeout))

    def wait_for_url(self, pattern: str, timeout: Optional[int] = None) -> None:
        """Wait until the page URL matches a pattern."""
        self._loop.run(self._async._wait_for_url(pattern, timeout))

    def wait_for_load(self, state: Optional[str] = None, timeout: Optional[int] = None) -> None:
        """Wait until the page reaches a load state."""
        self._loop.run(self._async._wait_for_load(state, timeout))

    def wait(self, ms: int) -> None:
        self._loop.run(self._async.wait(ms))

    # --- Screenshots & PDF ---

    def screenshot(
        self,
        full_page: Optional[bool] = None,
        clip: Optional[Dict[str, Any]] = None,
    ) -> bytes:
        return self._loop.run(self._async.screenshot(full_page=full_page, clip=clip))

    def pdf(self, **options: Any) -> bytes:
        """Print the page to PDF. Same keyword options as the async API:
        landscape, scale, background, margin_top/bottom/left/right,
        page_width, page_height, page_ranges, shrink_to_fit."""
        return self._loop.run(self._async.pdf(**options))

    # --- Evaluation ---

    def evaluate(self, expression: str) -> Any:
        """Evaluate a JS expression and return the deserialized value."""
        return self._loop.run(self._async.evaluate(expression))

    def eval(self, expression: str) -> Any:
        """Alias for :meth:`evaluate` (issue #144)."""
        return self._loop.run(self._async.evaluate(expression))

    def add_script(self, source: str) -> None:
        self._loop.run(self._async.add_script(source))

    def add_style(self, source: str) -> None:
        self._loop.run(self._async.add_style(source))

    def expose(self, name: str, fn: Union[str, Callable[..., Any]]) -> None:
        if callable(fn):
            async def _host(*args: Any) -> Any:
                # The user's function is synchronous and may block or call
                # back into this sync API; either would wedge the event loop
                # delivering the call, so it runs on a worker thread.
                import asyncio
                return await asyncio.get_running_loop().run_in_executor(None, lambda: fn(*args))

            self._loop.run(self._async.expose(name, _host))
            return
        self._loop.run(self._async.expose(name, fn))

    # --- Emulation ---

    def set_viewport(self, size: Dict[str, int]) -> None:
        self._loop.run(self._async.set_viewport(size))

    def viewport(self) -> Dict[str, int]:
        return self._loop.run(self._async.viewport())

    def emulate_media(
        self,
        *,
        media: Optional[str] = None,
        color_scheme: Optional[str] = None,
        reduced_motion: Optional[str] = None,
        forced_colors: Optional[str] = None,
        contrast: Optional[str] = None,
    ) -> None:
        self._loop.run(self._async.emulate_media(
            media=media,
            color_scheme=color_scheme,
            reduced_motion=reduced_motion,
            forced_colors=forced_colors,
            contrast=contrast,
        ))

    def set_content(self, html: str) -> None:
        self._loop.run(self._async.set_content(html))

    def set_geolocation(self, coords: Dict[str, float]) -> None:
        self._loop.run(self._async.set_geolocation(coords))

    def set_permission(self, name: str, state: str, origin: Optional[str] = None) -> None:
        self._loop.run(self._async.set_permission(name, state, origin))

    def set_window(self, **options: Any) -> None:
        self._loop.run(self._async.set_window(**options))

    def window(self) -> Dict[str, Any]:
        return self._loop.run(self._async.window())

    # --- Accessibility ---

    def a11y_tree(
        self,
        everything: Optional[bool] = None,
        root: Optional[str] = None,
    ) -> A11yNode:
        return self._loop.run(self._async.a11y_tree(everything, root))

    # --- Frames ---

    def frames(self) -> List[Page]:
        async_frames = self._loop.run(self._async.frames())
        return [Page(f, self._loop) for f in async_frames]

    def frame(self, name_or_url: str) -> Optional[Page]:
        async_frame = self._loop.run(self._async.frame(name_or_url))
        if async_frame is None:
            return None
        return Page(async_frame, self._loop)

    def main_frame(self) -> Page:
        return self

    # --- Lifecycle ---

    def bring_to_front(self) -> None:
        """Bring this page to the foreground."""
        self._loop.run(self._async.bring_to_front())

    def close(self) -> None:
        """Close this page."""
        self._loop.run(self._async.close())

    # --- Scrolling ---

    def scroll(self, direction: str = "down", amount: int = 3, selector: Optional[str] = None) -> None:
        """Scroll the page in a direction (up/down/left/right)."""
        self._loop.run(self._async.scroll(direction, amount, selector))

    # --- Network ---

    def route(
        self,
        pattern: str,
        action: Union[str, Dict[str, Any], Callable[[Route], None]],
    ) -> None:
        """Intercept network requests.

        action can be:
          - 'continue' — pass through
          - 'abort' — block the request
          - dict — static fulfill ({status, body, headers})
          - callable — handler function receiving Route
        """
        if isinstance(action, str):
            if action == "abort":
                async def _abort_handler(async_route: Any) -> None:
                    await async_route.abort()
                self._loop.run(self._async.route(pattern, _abort_handler))
            else:  # 'continue'
                async def _continue_handler(async_route: Any) -> None:
                    await async_route.continue_()
                self._loop.run(self._async.route(pattern, _continue_handler))
        elif isinstance(action, dict):
            fulfill_opts = action

            async def _fulfill_handler(async_route: Any) -> None:
                await async_route.fulfill(**fulfill_opts)
            self._loop.run(self._async.route(pattern, _fulfill_handler))
        else:
            # Callable handler — use sync decision pattern
            async def _sync_callback(async_route: Any) -> None:
                # A sync handler cannot await, so the body is read before it runs.
                sync_route = Route(async_route, await async_route.request.post_data())
                action(sync_route)
                decision = sync_route._decision
                opts = {k: v for k, v in decision.items() if k != "action" and v is not None}
                if decision["action"] == "fulfill":
                    await async_route.fulfill(**opts)
                elif decision["action"] == "abort":
                    await async_route.abort()
                else:
                    await async_route.continue_(**opts)

            self._loop.run(self._async.route(pattern, _sync_callback))

    def unroute(self, pattern: str) -> None:
        self._loop.run(self._async.unroute(pattern))

    def set_headers(self, headers: Dict[str, str]) -> None:
        self._loop.run(self._async.set_headers(headers))

    # --- Events ---

    def on_dialog(
        self,
        action: Union[str, Callable],
    ) -> None:
        """Handle browser dialogs.

        action can be:
          - 'accept' — auto-accept
          - 'dismiss' — auto-dismiss
          - callable — handler function receiving Dialog (sync)
        """
        from .dialog import Dialog as SyncDialog

        if isinstance(action, str):
            async def _simple_handler(dialog: Any) -> None:
                if action == "accept":
                    await dialog.accept()
                else:
                    await dialog.dismiss()
            self._async.on_dialog(_simple_handler)
        else:
            def _sync_callback(dialog: Any) -> None:
                sync_dialog = SyncDialog(dialog)
                action(sync_dialog)
                decision = sync_dialog._decision
                import asyncio
                # Safe: this callback fires from the background event loop thread,
                # so ensure_future schedules onto the already-running loop.
                if decision["action"] == "accept":
                    asyncio.ensure_future(dialog.accept(decision.get("prompt_text")))
                else:
                    asyncio.ensure_future(dialog.dismiss())

            self._async.on_dialog(_sync_callback)

    def on_console(self, mode: str = "collect") -> None:
        """Start collecting console messages. Retrieve with console_messages()."""
        def _collector(msg: Any) -> None:
            self._console_messages.append({"type": msg.type(), "text": msg.text()})
        self._async.on_console(_collector)

    def console_messages(self) -> List[Dict[str, str]]:
        """Return collected console messages."""
        return list(self._console_messages)

    def on_error(self, mode: str = "collect") -> None:
        """Start collecting page errors. Retrieve with errors()."""
        def _collector(error: Exception) -> None:
            self._errors.append({"message": str(error)})
        self._async.on_error(_collector)

    def errors(self) -> List[Dict[str, str]]:
        """Return collected errors."""
        return list(self._errors)

    def on_request(self, fn: Callable) -> None:
        """Register a callback for every outgoing request.

        fn receives a request-like object with sync methods:
        url(), method(), headers(), post_data().
        """
        import asyncio

        async def _wrapper(req: Any) -> None:
            try:
                pd = await req.post_data()
                fn(_SyncRequestData(req, pd))
            except Exception as e:
                import sys
                print(f"vibium: error in on_request callback: {e}", file=sys.stderr)

        def _sync_wrapper(req: Any) -> None:
            # Safe: callbacks fire from the background event loop thread,
            # so ensure_future schedules onto the already-running loop.
            asyncio.ensure_future(_wrapper(req))

        # Must run via loop thread: on_request() calls _ensure_data_collector()
        # which uses asyncio.ensure_future() and needs a running event loop.
        async def _register() -> None:
            self._async.on_request(_sync_wrapper)
        self._loop.run(_register())

    def on_response(self, fn: Callable) -> None:
        """Register a callback for every completed response.

        fn receives a response-like object with sync methods:
        url(), status(), headers(), body(), json().
        """
        import asyncio

        async def _wrapper(resp: Any) -> None:
            try:
                b = await resp.body()
                fn(_SyncResponseData(resp, b))
            except Exception as e:
                import sys
                print(f"vibium: error in on_response callback: {e}", file=sys.stderr)

        def _sync_wrapper(resp: Any) -> None:
            # Safe: callbacks fire from the background event loop thread,
            # so ensure_future schedules onto the already-running loop.
            asyncio.ensure_future(_wrapper(resp))

        # Must run via loop thread: on_response() calls _ensure_data_collector()
        # which uses asyncio.ensure_future() and needs a running event loop.
        async def _register() -> None:
            self._async.on_response(_sync_wrapper)
        self._loop.run(_register())

    def on_download(self, fn: Callable) -> None:
        """Register a callback for file downloads.

        fn receives a SyncDownload object with methods: url(), suggested_filename(),
        path(), save_as(), and dict access for backward compatibility.
        """
        import asyncio

        async def _wrapper(dl: Any) -> None:
            try:
                file_path = await dl.path()
                sync_dl = SyncDownload({
                    "url": dl.url(),
                    "suggested_filename": dl.suggested_filename(),
                    "path": file_path,
                })
                fn(sync_dl)
            except Exception as e:
                import sys
                print(f"vibium: error in on_download callback: {e}", file=sys.stderr)

        def _sync_wrapper(dl: Any) -> None:
            asyncio.ensure_future(_wrapper(dl))

        async def _register() -> None:
            self._async.on_download(_sync_wrapper)
        self._loop.run(_register())

    def on_web_socket(self, fn: Callable) -> None:
        """Listen for WebSocket connections opened by the page.

        fn receives a WebSocketInfo object with sync methods: url(), on_message(), on_close(), is_closed().

        Blocks until the engine has acknowledged the monitor install, and
        raises if it failed, the only place a sync caller can see it (#351).
        """
        # Must run via loop thread: on_web_socket() schedules the setup
        # command and needs a running event loop. Awaiting it here cannot
        # deadlock: the coroutine runs on the loop thread, which stays free
        # to run the receive loop that resolves it.
        async def _register() -> None:
            self._async.on_web_socket(fn)
            try:
                await self._async._when_web_socket_setup()
            except BaseException:
                # A raised call must have no effect: unregister so a retry
                # registers once and re-sends the install.
                if fn in self._async._ws_callbacks:
                    self._async._ws_callbacks.remove(fn)
                raise
        self._loop.run(_register())

    def remove_all_listeners(self, event: Optional[str] = None) -> None:
        # On the loop thread: removal may send the collector's teardown.
        async def _remove() -> None:
            self._async.remove_all_listeners(event)
        self._loop.run(_remove())
        if not event or event == "console":
            self._console_messages.clear()
        if not event or event == "error":
            self._errors.clear()
        if not event or event == "navigation":
            pass  # navigation callbacks are on async page


class _SyncRequestData:
    """Lightweight wrapper exposing request data as sync methods."""

    def __init__(self, req: Any, post_data: Optional[str]) -> None:
        self._req = req
        self._post_data = post_data

    def url(self) -> str:
        """The request URL."""
        return self._req.url()

    def method(self) -> str:
        """The HTTP method (GET, POST, etc.)."""
        return self._req.method()

    def headers(self) -> Dict[str, str]:
        """Request headers as a dict."""
        return self._req.headers()

    def post_data(self) -> Optional[str]:
        """Request body / post data."""
        return self._post_data


class _SyncResponseData:
    """Lightweight wrapper exposing response data as sync methods."""

    def __init__(self, resp: Any, body: Optional[str]) -> None:
        self._resp = resp
        self._body = body

    def url(self) -> str:
        """The response URL."""
        return self._resp.url()

    def status(self) -> int:
        """The HTTP status code."""
        return self._resp.status()

    def headers(self) -> Dict[str, str]:
        """Response headers as a dict."""
        return self._resp.headers()

    def body(self) -> Optional[str]:
        """Response body as a string. Requires a data collector (set up by on_response or capture.response)."""
        return self._body

    def json(self) -> Any:
        """Response body parsed as JSON. Requires a data collector (set up by on_response or capture.response)."""
        import json as _json
        if self._body is None:
            return None
        return _json.loads(self._body)


class SyncDownload(dict):
    """Download result with dict access (backward-compatible) plus save_as().

    Supports result["url"], result["suggested_filename"], result["path"],
    and result.save_as(dest).
    """

    def save_as(self, dest: str) -> None:
        """Copy the downloaded file to *dest*."""
        src = self.get("path")
        if not src:
            raise RuntimeError("Download failed or path not available")
        import os
        os.makedirs(os.path.dirname(os.path.abspath(dest)), exist_ok=True)
        shutil.copy2(src, dest)

    def url(self) -> str:
        """The URL of the download."""
        return self["url"]

    def suggested_filename(self) -> str:
        """The filename suggested by the server (from Content-Disposition)."""
        return self["suggested_filename"]

    def path(self) -> Optional[str]:
        return self.get("path")


class _SyncCapturedResponse:
    """Returned by capture.response(). Usable as context manager or direct call."""

    def __init__(self, page: Page, pattern: str, timeout: Optional[int] = None) -> None:
        self._page = page
        self._pattern = pattern
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Optional[Dict[str, Any]] = None

    def __enter__(self) -> _SyncCapturedResponse:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_response(self._pattern, self._timeout)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            resp = self._page._loop.run(self._wait_coro)
            body = self._page._loop.run(resp.body())
            self.value = {"url": resp.url(), "status": resp.status(), "headers": resp.headers(), "body": body}


class _SyncCapturedRequest:
    """Returned by capture.request(). Usable as context manager or direct call."""

    def __init__(self, page: Page, pattern: str, timeout: Optional[int] = None) -> None:
        self._page = page
        self._pattern = pattern
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Optional[Dict[str, Any]] = None

    def __enter__(self) -> _SyncCapturedRequest:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_request(self._pattern, self._timeout)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            req = self._page._loop.run(self._wait_coro)
            post_data = self._page._loop.run(req.post_data())
            self.value = {"url": req.url(), "method": req.method(), "headers": req.headers(), "post_data": post_data}


class _SyncCapturedNavigation:
    """Returned by capture.navigation(). Usable as context manager or direct call."""

    def __init__(self, page: Page, timeout: Optional[int] = None) -> None:
        self._page = page
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Optional[str] = None

    def __enter__(self) -> _SyncCapturedNavigation:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_navigation(self._timeout)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            self.value = self._page._loop.run(self._wait_coro)


class _SyncCapturedDownload:
    """Returned by capture.download(). Usable as context manager or direct call."""

    def __init__(self, page: Page, timeout: Optional[int] = None) -> None:
        self._page = page
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Optional[Dict[str, Any]] = None

    def __enter__(self) -> _SyncCapturedDownload:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_download(self._timeout)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            dl = self._page._loop.run(self._wait_coro)
            file_path = self._page._loop.run(dl.path(), timeout=PATH_TIMEOUT + SYNC_SLACK)
            self.value = SyncDownload({"url": dl.url(), "suggested_filename": dl.suggested_filename(), "path": file_path})


class _SyncCapturedDialog:
    """Returned by capture.dialog(). Usable as context manager or direct call."""

    def __init__(self, page: Page, timeout: Optional[int] = None) -> None:
        self._page = page
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Optional[Dict[str, Any]] = None

    def __enter__(self) -> _SyncCapturedDialog:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_dialog(self._timeout, auto_dismiss=True)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            dialog = self._page._loop.run(self._wait_coro)
            self.value = {
                "type": dialog.type(),
                "message": dialog.message(),
                "default_value": dialog.default_value(),
            }


class _SyncCapturedEvent:
    """Returned by capture.event(). Usable as context manager or direct call."""

    def __init__(self, page: Page, name: str, timeout: Optional[int] = None) -> None:
        self._page = page
        self._name = name
        self._timeout = timeout
        self._wait_coro: Any = None
        self.value: Any = None

    def __enter__(self) -> _SyncCapturedEvent:
        self._wait_coro = self._page._loop.run(
            self._page._async._setup_capture_event(self._name, self._timeout)
        )
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        if exc_type is None and self._wait_coro:
            self.value = self._page._loop.run(self._wait_coro)


class _SyncCaptureNamespace:
    """Namespace for capture methods on sync Page."""

    def __init__(self, page: Page) -> None:
        self._page = page

    def response(self, pattern: str, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[Dict[str, Any], _SyncCapturedResponse]:
        """Wait for a response matching a URL pattern.

        With fn: sets up listener, runs fn, waits, returns dict.
        Without fn: returns context manager. Use with-block and .value.
        """
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_response(pattern, timeout)
            )
            fn()
            resp = self._page._loop.run(wait_coro)
            body = self._page._loop.run(resp.body())
            return {"url": resp.url(), "status": resp.status(), "headers": resp.headers(), "body": body}
        return _SyncCapturedResponse(self._page, pattern, timeout)

    def request(self, pattern: str, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[Dict[str, Any], _SyncCapturedRequest]:
        """Wait for a request matching a URL pattern.

        With fn: sets up listener, runs fn, waits, returns dict.
        Without fn: returns context manager. Use with-block and .value.
        """
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_request(pattern, timeout)
            )
            fn()
            req = self._page._loop.run(wait_coro)
            post_data = self._page._loop.run(req.post_data())
            return {"url": req.url(), "method": req.method(), "headers": req.headers(), "post_data": post_data}
        return _SyncCapturedRequest(self._page, pattern, timeout)

    def navigation(self, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[str, _SyncCapturedNavigation]:
        """Wait for a navigation event. Resolves with URL string."""
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_navigation(timeout)
            )
            fn()
            return self._page._loop.run(wait_coro)
        return _SyncCapturedNavigation(self._page, timeout)

    def download(self, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[SyncDownload, _SyncCapturedDownload]:
        """Wait for a download event."""
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_download(timeout)
            )
            fn()
            dl = self._page._loop.run(wait_coro)
            file_path = self._page._loop.run(dl.path(), timeout=PATH_TIMEOUT + SYNC_SLACK)
            return SyncDownload({"url": dl.url(), "suggested_filename": dl.suggested_filename(), "path": file_path})
        return _SyncCapturedDownload(self._page, timeout)

    def dialog(self, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[Dict[str, Any], _SyncCapturedDialog]:
        """Wait for a dialog event. The dialog is dismissed as soon as it is
        captured, so a fn that blocks on it (e.g. a synchronous alert() via
        evaluate) gets unblocked instead of deadlocking."""
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_dialog(timeout, auto_dismiss=True)
            )
            fn()
            dialog = self._page._loop.run(wait_coro)
            return {
                "type": dialog.type(),
                "message": dialog.message(),
                "default_value": dialog.default_value(),
            }
        return _SyncCapturedDialog(self._page, timeout)

    def event(self, name: str, fn: Optional[Callable] = None, timeout: Optional[int] = None) -> Union[Any, _SyncCapturedEvent]:
        """Wait for a named event.

        Known events route through their dedicated captures so the result is a
        sync shape (a dict, or a SyncDownload) and a dialog is auto-dismissed,
        matching capture.response/request/navigation/download/dialog. Without
        this, response/request/download/dialog returned raw async objects whose
        methods are coroutines, and dialog deadlocked the page (#915, #146).
        """
        if name == "response":
            return self.response("**", fn, timeout)
        if name == "request":
            return self.request("**", fn, timeout)
        if name == "navigation":
            return self.navigation(fn, timeout)
        if name == "download":
            return self.download(fn, timeout)
        if name == "dialog":
            return self.dialog(fn, timeout)
        # console and error are already sync-safe (ConsoleMessage / Exception).
        if fn is not None:
            wait_coro = self._page._loop.run(
                self._page._async._setup_capture_event(name, timeout)
            )
            fn()
            return self._page._loop.run(wait_coro)
        return _SyncCapturedEvent(self._page, name, timeout)


class _SyncWaitUntilNamespace:
    """Namespace for waitUntil methods on sync Page. Also callable for waitForFunction."""

    def __init__(self, page: Page) -> None:
        self._page = page

    def __call__(self, fn: str, timeout: Optional[int] = None) -> Any:
        """Wait until a function returns a truthy value."""
        return self._page._loop.run(self._page._async._wait_for_function(fn, timeout))

    def url(self, pattern: str, timeout: Optional[int] = None) -> None:
        """Wait until the page URL matches a pattern."""
        self._page._loop.run(self._page._async._wait_for_url(pattern, timeout))

    def loaded(self, state: Optional[str] = None, timeout: Optional[int] = None) -> None:
        """Wait until the page reaches a load state."""
        self._page._loop.run(self._page._async._wait_for_load(state, timeout))
