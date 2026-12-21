package com.vibium.engine;

import com.vibium.Browser;
import com.vibium.Element;
import com.vibium.Page;
import com.vibium.Vibium;
import com.vibium.types.SelectorOptions;
import com.vibium.types.StartOptions;
import org.junit.jupiter.api.*;

import java.util.List;

import static org.junit.jupiter.api.Assertions.*;

/**
 * An element acts on the element it was found as. Both buttons match text "Save",
 * and best match prefers the shorter "Save", so a lost index or locator acts on it.
 */
@TestInstance(TestInstance.Lifecycle.PER_CLASS)
@RequiresCapability("core")
public class ElementIndexTest {

    private static final String PAGE = "<html><body>"
        + "<button onclick=\"document.getElementById('out').textContent='Save draft'\">Save draft</button>"
        + "<button onclick=\"document.getElementById('out').textContent='Save'\">Save</button>"
        + "<div id='out'></div>"
        + "<script>document.addEventListener('mouseup', (e) => { document.getElementById('out').textContent = 'up:' + e.target.textContent; });</script>"
        + "</body></html>";

    private Browser browser;

    @BeforeAll
    void setUp() {
        browser = Vibium.start(new StartOptions().headless(true));
    }

    @AfterAll
    void tearDown() {
        if (browser != null) browser.stop();
    }

    @Test
    void firstOfATextFilteredFindAllClicksItself() {
        Page page = browser.page();
        page.setContent(PAGE);
        List<Element> saves = page.findAll(new SelectorOptions().role("button").text("Save"));
        assertEquals("Save draft", saves.get(0).info().text());
        saves.get(0).click();
        assertEquals("Save draft", page.evaluate("document.getElementById('out').textContent"));
    }

    @Test
    void dragToATargetFoundByTextDropsOnIt() {
        Page page = browser.page();
        page.setContent(PAGE);
        Element target = page.find(new SelectorOptions().text("Save draft"));
        page.find(new SelectorOptions().css("button:nth-of-type(2)")).dragTo(target);
        assertEquals("up:Save draft", page.evaluate("document.getElementById('out').textContent"));
    }
}
