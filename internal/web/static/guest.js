(() => {
  'use strict';
  if (location.pathname !== '/g') return;
  let token = location.hash.slice(1);
  history.replaceState(null, '', '/g');
  addEventListener('DOMContentLoaded', () => {
    const button = document.querySelector('#guest-continue');
    const message = document.querySelector('#guest-message');
    if (!/^[a-f0-9]{64}$/.test(token)) {
      token = '';
      button.disabled = true;
      message.textContent = chessText('guestMissing');
    }
    button.addEventListener('click', async () => {
      button.disabled = true;
      try {
        const response = await fetch('/guest-sessions', {method: 'POST', headers: {'Content-Type': 'application/x-www-form-urlencoded', Accept: 'application/json'}, body: new URLSearchParams({token})});
        if (!response.ok) {
          message.textContent = chessText('guestUnavailable');
          button.disabled = false;
          return;
        }
        const result = await response.json();
        token = '';
        location.replace(result.url);
      } catch (_) {
        message.textContent = chessText('guestInterrupted');
        button.disabled = false;
      }
    });
  });
})();
