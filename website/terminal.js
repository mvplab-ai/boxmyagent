'use strict';
// These reviewed Asciicast v2 streams contain plain output only. Never evaluate shell text.
(() => {
  const players = document.querySelectorAll('.terminal-replay');
  let stopActive = () => {};
  document.addEventListener('play', () => stopActive(), true);
  for (const player of players) {
    const view = player.querySelector('pre');
    const toggle = player.querySelector('button');
    const timeline = player.querySelector('input');
    const elapsed = player.querySelector('output');
    const clip = player.closest('.clip');
    const events = JSON.parse(player.querySelector('script').textContent);
    const duration = events[events.length - 1][0];
    timeline.max = duration;
    let frame = 0;
    let next = 0;
    const clock = at => Math.floor(at / 60) + ':' + String(Math.floor(at % 60)).padStart(2, '0');
    function show(at, reset = false) {
      if (reset) {
        view.textContent = '';
        next = 0;
      }
      while (next < events.length && events[next][0] <= at) {
        view.append(document.createTextNode(events[next][2]));
        next++;
        view.scrollTop = view.scrollHeight;
      }
      timeline.value = at;
      elapsed.textContent = clock(at) + ' / ' + clock(duration);
      timeline.setAttribute('aria-valuetext', elapsed.textContent);
    }
    function pause() {
      cancelAnimationFrame(frame);
      frame = 0;
      toggle.textContent = next === events.length ? 'Replay' : 'Play';
    }
    toggle.onclick = () => {
      if (frame) { pause(); return; }
      stopActive();
      stopActive = pause;
      document.querySelectorAll('video').forEach(video => video.pause());
      if (next === events.length) show(0, true);
      const start = performance.now() - Number(timeline.value) * 1000;
      function tick(now) {
        const at = Math.max(0, (now - start) / 1000);
        show(Math.min(at, duration));
        if (at >= duration) pause();
        else frame = requestAnimationFrame(tick);
      }
      toggle.textContent = 'Pause';
      frame = requestAnimationFrame(tick);
    };
    timeline.oninput = () => { show(Number(timeline.value), true); pause(); };
    for (const parent of [clip, player]) {
      parent?.addEventListener('toggle', () => { if (!parent.open) pause(); });
    }
    show(0);
    player.hidden = false;
  }
})();
