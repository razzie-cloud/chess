package app

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/chess/internal/store"
	"github.com/razzie-cloud/chess/tests/browser"
)

func TestBrowserUndoApprovalAndRejection(t *testing.T) {
	s := httpStore(t)
	f := newHTTPFixture(t, s)
	c, err := s.Create(t.Context(), f.owner, uuid.NewString(), store.Setup{Name: "Undo opponent", Color: "w", Mode: "standard"})
	if err != nil {
		t.Fatal(err)
	}
	owner := browserFixture(t, f)
	guest := browserFixture(t, f)
	guest.Navigate(f.cfg.ShareOrigin + "/g")
	guest.Run(`const res=await fetch('/guest-sessions',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','Accept':'application/json'},body:new URLSearchParams({token:` + browser.Quote(c.PlayingToken) + `})});assert(res.ok,'guest exchange failed');`)
	guest.Navigate(f.cfg.ShareOrigin + "/play/" + c.ID)
	owner.Navigate(f.cfg.Origin + "/matches/" + c.ID)
	owner.Run(`assert(el('[data-undo]').disabled,'undo enabled before first move');el('[popovertarget=game-menu]').click();assert(getComputedStyle(el('[data-undo]')).opacity==='0.5','disabled styling missing');assert(!document.querySelector('.match-sidebar [data-undo],.match-sidebar .undo-controls'),'idle undo occupies sidebar');el('#game-menu').hidePopover();window.board=el('#match-board');el('#move-form input[name=uci]').value='e2e4';el('#move-form').requestSubmit();await wait(()=>!el('[data-undo]').disabled);el('[popovertarget=game-menu]').click();el('[data-undo]').click();await wait(()=>document.querySelector('.undo-controls')?.textContent.includes('Waiting for your opponent'));assert(el('[data-undo]').disabled,'pending undo enabled');assert(!el('#game-menu').matches(':popover-open'),'request kept menu open');`)
	guest.Run(`await wait(()=>document.querySelector('form[action$="/undo-reject"]'),10000);assert(!JSON.parse(el('#match-state').dataset.state).legal?.length,'moves allowed while pending');window.board=el('#match-board');`)
	for _, theme := range []string{"light", "dark"} {
		guest.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
		for _, width := range []int{320, 390, 768, 1440} {
			guest.Viewport(width, 1000)
			guest.Run(`await frame();assert(document.documentElement.scrollWidth<=innerWidth,'undo controls overflow');`)
			if width == 390 || width == 1440 {
				screenshot(t, guest, fmt.Sprintf("undo-pending-%s-%d", theme, width))
			}
		}
	}
	guest.Run(`el('form[action$="/undo-reject"] button').click();await wait(()=>!document.querySelector('form[action$="/undo-reject"]'));assert(el('#match-board')===board,'decision replaced board');`)
	owner.Run(`await wait(()=>document.querySelector('.undo-controls [role=alert]')?.textContent.includes('rejected'),10000);assert(el('#match-board')===board,'rejection replaced board');assert(el('#match-board [data-square=e4] img'),'rejection rewound move');el('[popovertarget=game-menu]').click();el('[data-undo]').focus();assert(document.activeElement===el('[data-undo]'),'undo not keyboard accessible');el('[data-undo]').click();await wait(()=>document.querySelector('.undo-controls')?.textContent.includes('Waiting for your opponent'));`)
	guest.Run(`await wait(()=>document.querySelector('form[action$="/undo-approve"]'),10000);el('form[action$="/undo-approve"] button').click();await wait(()=>!document.querySelector('form[action$="/undo-approve"]'));await wait(()=>document.querySelector('#match-board [data-square=e2] img'));`)
	owner.Run(`await wait(()=>document.querySelector('.undo-controls [role=alert]')?.textContent.includes('approved'),10000);assert(el('[data-undo]').disabled,'undo enabled after returning to start');await wait(()=>document.querySelector('#match-board [data-square=e2] img'));assert(el('#match-board')===board,'approval replaced board');assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
	owner.Navigate(f.cfg.Origin + "/matches/" + c.ID)
	owner.Run(`assert(el('.undo-controls [role=alert]').textContent.includes('approved'),'reload lost outcome');`)
	// Age the approval to exercise the real expiry without a thirty-second sleep.
	if _, err := s.DB.ExecContext(t.Context(), `UPDATE matches SET undo_approved_at=clock_timestamp()-interval '26 seconds' WHERE id=$1`, c.ID); err != nil {
		t.Fatal(err)
	}
	owner.Navigate(f.cfg.Origin + "/matches/" + c.ID)
	owner.Run(`const remaining=Date.parse(el('[data-undo-expires]').dataset.undoExpires)-Date.now();assert(remaining>0&&remaining<4100,'reload restarted approval timer');await wait(()=>!document.querySelector('.undo-controls'),7000);`)
	m, err := s.Snapshot(t.Context(), c.ID, store.Auth{Owner: f.owner})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Mutate(t.Context(), c.ID, store.Auth{Owner: f.owner}, store.Mutation{RequestID: uuid.NewString(), Revision: m.Revision, Action: "view-replace"}); err != nil {
		t.Fatal(err)
	}
	owner.Run(fmt.Sprintf(`await wait(()=>JSON.parse(el('#match-state').dataset.state).revision===%d,10000);assert(!document.querySelector('.undo-controls'),'poll revived expired approval');`, m.Revision+1))
	owner.Navigate(f.cfg.Origin + "/matches/" + c.ID)
	owner.Run(`assert(!document.querySelector('.undo-controls'),'reload revived expired approval');`)

	m, err = s.Snapshot(t.Context(), c.ID, store.Auth{Owner: f.owner})
	if err != nil {
		t.Fatal(err)
	}
	guest.Navigate(f.cfg.ShareOrigin + "/watch/" + m.ViewToken)
	guest.Run(`assert(!document.querySelector('.undo-controls'),'viewer has undo controls');assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
	owner.AssertNoErrors()
	guest.AssertNoErrors()
}

func TestBrowserBotUndoAutomaticallyApproved(t *testing.T) {
	s := httpStore(t)
	f := newHTTPFixture(t, s)
	c, err := s.Create(t.Context(), f.owner, uuid.NewString(), store.Setup{Opponent: "bot", BotEngine: "patricia", BotLevel: 3, Color: "w", Mode: "standard"})
	if err != nil {
		t.Fatal(err)
	}
	b := browserFixture(t, f)
	b.Navigate(f.cfg.Origin + "/matches/" + c.ID)
	b.Run(`assert(el('[data-undo]').disabled,'undo before move');el('#move-form input[name=uci]').value='e2e4';el('#move-form').requestSubmit();await wait(()=>!el('[data-undo]').disabled);el('[popovertarget=game-menu]').click();el('[data-undo]').click();await wait(()=>JSON.parse(el('#match-state').dataset.state).revision===2);await wait(()=>document.querySelector('#match-board [data-square=e2] img'));assert(!document.querySelector('.undo-controls'),'bot undo displayed a notice');assert(el('[data-undo]').disabled,'undo after reset');assert(cspErrors.length===0,JSON.stringify(cspErrors));`)
	b.AssertNoErrors()
}
