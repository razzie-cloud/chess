package app

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/razzie-cloud/chess/internal/bot"
)

func TestBotSetupBrowser(t *testing.T) {
	f := newHTTPFixture(t, nil)
	enableBot(t, f, nil)
	b := browserFixture(t, f)
	for _, theme := range []string{"light", "dark"} {
		b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
		for _, width := range []int{320, 390, 768, 1440} {
			b.Viewport(width, 1100)
			for _, path := range []string{"/matches/new", "/matches/new?mode=chess960", "/create"} {
				b.Navigate(f.cfg.Origin + path)
				b.Run(`
await wait(()=>document.querySelector('#setup-opponent'));
const name=el('#setup input[name=name]');name.value='Guest draft';
const opponent=el('#setup-opponent');
assert(opponent.options.length===4,'opponent choices');
assert(opponent.options[1].text==='Chess bot - Stockfish'&&opponent.options[2].text==='Chess bot - Patricia','engine names');
assert(opponent.options[3].text==='Chess bot - Maia 3','Maia option');
assert(opponent.options[3].disabled === (el('#mode').value==='chess960'),'Maia variant availability');
assert(!document.querySelector('footer a'),'footer source link');
const maiaSource=el('[data-maia-source]');
assert(!visible(maiaSource),'Maia source visible for guest');
if (!opponent.options[3].disabled) {
  opponent.value='bot:maia';opponent.dispatchEvent(new Event('change',{bubbles:true}));
  assert(visible(maiaSource)&&maiaSource.querySelector('a[href^="https://github.com/razzie/maia3-go/tree/"]'),'Maia source missing');
}
assert(!document.querySelector('[name=bot_engine]'),'separate engine selector');
opponent.value='bot:stockfish';opponent.dispatchEvent(new Event('change',{bubbles:true}));
assert(!name.required,'bot still needs guest name');
assert(!visible(maiaSource),'Maia source visible for Stockfish');
const level=el('[name=bot_level]');
assert(!level.disabled&&visible(level)&&level.type==='range'&&level.min==='1'&&level.max==='5'&&level.step==='1','difficulty slider');
assert(level.value==='3'&&el('#setup-bot-difficulty').value==='3 · Medium','default difficulty');
for(const [index,label] of ['Easiest','Easy','Medium','Hard','Hardest'].entries()) {
  level.value=String(index+1);level.dispatchEvent(new Event('input',{bubbles:true}));
  assert(el('#setup-bot-difficulty').value===String(index+1)+' · '+label,'difficulty name');
  assert(level.getAttribute('aria-valuetext')===el('#setup-bot-difficulty').value,'accessible difficulty');
}
level.value='4';level.dispatchEvent(new Event('input',{bubbles:true}));
opponent.value='bot:patricia';opponent.dispatchEvent(new Event('change',{bubbles:true}));
assert(!visible(name),'guest field visible for bot');
assert(!visible(maiaSource),'Maia source visible for Patricia');
assert(!new FormData(el('#setup')).has('uci'),'setup submitted a move');
assert(new FormData(el('#setup')).get('bot_level')==='4'&&new FormData(el('#setup')).get('opponent')==='bot:patricia','bot choices not submitted');
assert(document.documentElement.scrollWidth<=innerWidth,'bot setup overflow');
opponent.value='guest';opponent.dispatchEvent(new Event('change',{bubbles:true}));
assert(name.required&&name.value==='Guest draft'&&level.disabled,'guest draft lost');
assert(!new FormData(el('#setup')).has('bot_level'),'inactive difficulty submitted');
opponent.value='bot:patricia';opponent.dispatchEvent(new Event('change',{bubbles:true}));
assert(level.value==='4','difficulty lost after switch');
level.focus();assert(document.activeElement===level,'slider keyboard focus');
assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
				b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "ArrowRight", "code": "ArrowRight", "windowsVirtualKeyCode": 39})
				b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "ArrowRight", "code": "ArrowRight", "windowsVirtualKeyCode": 39})
				b.Run(`assert(el('[name=bot_level]').value==='5'&&el('#setup-bot-difficulty').value==='5 · Hardest','slider arrow key');`)

				if path == "/matches/new" && (width == 390 || width == 1440) {
					screenshot(t, b, fmt.Sprintf("setup-bot-%s-%d", theme, width))
					b.Run(`el('#setup-opponent').value='bot:maia';el('#setup-opponent').dispatchEvent(new Event('change',{bubbles:true}));`)
					screenshot(t, b, fmt.Sprintf("setup-maia-%s-%d", theme, width))
					b.Run(`el('#setup-opponent').value='bot:patricia';el('#setup-opponent').dispatchEvent(new Event('change',{bubbles:true}));`)
				}
				b.Run(`el('#setup').dispatchEvent(new Event('submit'));`)
			}
		}
	}
	// Navigation mounts the opponent controls again without replacing the header.
	b.Navigate(f.cfg.Origin + "/matches/new")
	b.Run(`const header=el('.cloud-header');el('[popovertarget=new-game-menu]').click();await frame();el('#new-game-menu a[href="/create"]').click();await wait(()=>document.querySelector('#editor-board')&&document.querySelector('#setup-opponent'));assert(el('.cloud-header')===header,'navigation replaced shell');el('#setup-opponent').value='bot:patricia';el('#setup-opponent').dispatchEvent(new Event('change',{bubbles:true}));el('[name=bot_level]').value='5';el('input[name=source][value=fen]').click();el('#edit-fen').value='bad FEN';el('button[formaction]').click();`)
	waitDocument(t, b, `document.querySelector('[data-error-summary]')`)
	b.Run(`assert(el('#setup-opponent').value==='bot:patricia'&&el('[name=bot_level]').value==='5'&&el('#setup-bot-difficulty').value==='5 · Hardest','validation lost bot selection');assert(!el('[name=name]').required,'error requires guest name');assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
	b.AssertNoErrors()
}

func TestBotPlayBrowser(t *testing.T) {
	binaries := map[string]string{"stockfish": os.Getenv("STOCKFISH_TEST_PATH"), "patricia": os.Getenv("PATRICIA_TEST_PATH"), "maia": os.Getenv("MAIA_TEST_URL")}
	if binaries["stockfish"] == "" && binaries["patricia"] == "" && binaries["maia"] == "" {
		t.Skip("set engine _TEST_PATH variables for real bot browser play")
	}
	storage := httpStore(t)
	f := newHTTPFixture(t, storage)
	enableBot(t, f, storage)
	token := strings.Repeat("x", 32)
	callback := httptest.NewServer(BotHandler(storage, token))
	defer callback.Close()
	worker := bot.NewWorker(token, callback.URL+"/bot/moves", binaries, 2)
	engine := httptest.NewServer(worker.Handler())
	defer engine.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	dispatched := make(chan struct{})
	go func() {
		defer close(dispatched)
		DispatchBots(ctx, storage, engine.URL+"/jobs", callback.URL+"/bot/moves", token)
	}()
	defer func() { cancel(); <-done; <-dispatched }()
	b := browserFixture(t, f)
	for _, engineName := range []string{"stockfish", "patricia", "maia"} {
		if binaries[engineName] == "" {
			t.Logf("set %s_TEST_PATH to include this engine in browser acceptance", strings.ToUpper(engineName))
			continue
		}
		for _, variant := range []struct {
			path, color string
			level       int
		}{
			{"/matches/new", "b", 1},
			{"/matches/new?mode=chess960", "b", 3},
			{"/create", "w", 5},
		} {
			if engineName == "maia" && strings.Contains(variant.path, "chess960") {
				continue
			}
			t.Logf("engine=%s path=%s level=%d", engineName, variant.path, variant.level)
			b.Navigate(f.cfg.Origin + variant.path)
			b.Run(fmt.Sprintf(`el('#setup-opponent').value='bot:%s';el('#setup-opponent').dispatchEvent(new Event('change',{bubbles:true}));el('[name=bot_level]').value='%d';el('[name=color][value=%s]').click();el('#setup').requestSubmit();`, engineName, variant.level, variant.color))
			waitDocument(t, b, `document.querySelector('#match-board img')`)
			b.Run(fmt.Sprintf(`assert(!document.querySelector('[data-playing-link],form[action$="/guest-link"]'),'guest credentials in bot match');assert(el('h1').textContent.includes(%q),'difficulty label lost');`, bot.Name(engineName, variant.level)))
			if variant.color == "b" {
				// Include dispatch, engine initialization/search, callback and UI polling.
				b.Run(`await wait(()=>JSON.parse(el('#match-state').dataset.state).history?.length===1,10000);assert(JSON.parse(el('#match-state').dataset.state).history[0].Actor==='bot','first move not from engine');`)
			} else {
				b.Run(`el('#move-form input[name=uci]').value='e2e4';el('#move-form').requestSubmit();await wait(()=>JSON.parse(el('#match-state').dataset.state).history?.length===2,10000);assert(JSON.parse(el('#match-state').dataset.state).history[1].Actor==='bot','response missing');`)
			}
			b.Run(`assert(JSON.parse(el('#match-state').dataset.state).legal.length>0,'owner turn not unlocked');assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
		}
	}
	b.AssertNoErrors()
}
