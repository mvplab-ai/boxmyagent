'use strict';
(() => {
  const one = s => document.querySelector(s);
  const all = s => Array.from(document.querySelectorAll(s));
  const doc = document.documentElement;
  const home = document.body.dataset.home;
  const theme = one('.theme');
  const menu = one('.menu');
  const sidebar = one('#sidebar');
  const notice = one('.notice');
  const options = one('.options');
  const dialog = one('dialog');
  const search = one('.query input');
  const results = one('.hits');
  let selected = 0;
  let timer;
  function inform(msg) {
    notice.textContent = msg;
    clearTimeout(timer);
    timer = setTimeout(() => { notice.textContent = ''; }, 1600);
  }
  function setTheme(mode) {
    doc.dataset.theme = mode;
    theme.title = 'Switch to ' + (mode === 'dark' ? 'light' : 'dark') + ' theme';
    theme.setAttribute('aria-label', theme.title);
  }
  let mode;
  try { mode = localStorage.getItem('docs-theme'); } catch {}
  setTheme(mode || (matchMedia('(prefers-color-scheme:dark)').matches ? 'dark' : 'light'));
  theme.onclick = () => {
    setTheme(doc.dataset.theme === 'dark' ? 'light' : 'dark');
    try { localStorage.setItem('docs-theme', doc.dataset.theme); } catch {}
  };
  function mobile(open) {
    document.body.classList.toggle('nav-open', open);
    doc.classList.toggle('open', open && Boolean(sidebar));
    menu.setAttribute('aria-expanded', String(open));
    if (open) revealCurrent();
  }
  menu.onclick = () => mobile(menu.getAttribute('aria-expanded') !== 'true');
  one('.veil')?.addEventListener('click', () => mobile(false));
  sidebar?.addEventListener('click', e => { if (e.target.closest('a')) mobile(false); });
  function revealCurrent() {
    if (!sidebar) return;
    const here = sidebar.querySelector('[aria-current]');
    if (here.offsetTop > sidebar.clientHeight - 55) sidebar.scrollTop = here.offsetTop - sidebar.clientHeight / 2;
  }
  revealCurrent();
  document.addEventListener('click', e => {
    if (options && !options.contains(e.target)) options.open = false;
  });
  async function copy(text, message) {
    try {
      await navigator.clipboard.writeText(text);
      inform(message);
      return;
    } catch {}
    const field = document.createElement('textarea');
    field.value = text;
    field.style.cssText = 'position:fixed;top:0;left:-9999px;';
    document.body.appendChild(field);
    field.select();
    const ok = document.execCommand('copy');
    field.remove();
    inform(ok ? message : 'Open the Markdown version to copy manually');
  }
  one('.pagecopy')?.addEventListener('click', () => copy(JSON.parse(one('#markdown').textContent), 'Page copied as Markdown'));
  for (const button of all('.copy')) {
    button.onclick = () => copy(button.closest('.sample').querySelector('pre code').textContent, 'Code copied');
  }
  // Video stays optional. Native controls, direct files and text work without JS.
  const clips = all('.clip');
  for (const video of all('video[data-notes]')) {
    const notes = JSON.parse(video.dataset.notes);
    const caption = video.nextElementSibling;
    // Local file URLs cannot reliably load a sidecar text track across browsers.
    if (window.VTTCue && video.addTextTrack) {
      const track = video.addTextTrack('captions', 'English', 'en');
      notes.forEach(([start, text], index) => {
        const end = notes[index+1]?.[0] ?? Number(video.dataset.duration);
        const cue = new VTTCue(start, end, text);
        cue.line = 0;
        track.addCue(cue);
      });
    }
    let current = -1;
    video.ontimeupdate = () => {
      const index = notes.filter(([start]) => start <= video.currentTime).length - 1;
      if (index === current || index < 0) return;
      current = index;
      caption.textContent = notes[current][1];
      caption.hidden = false;
    };
  }
  function revealClip() {
    const target = document.getElementById(location.hash.slice(1));
    const clip = target?.closest('.clip');
    if (!clip) return;
    if (filter?.value) {
      filter.value = '';
      filter.oninput();
    }
    clip.open = true;
    if (target.matches('.transcript')) target.open = true;
    clip.scrollIntoView();
  }
  clips.forEach(clip => {
    const video = clip.querySelector('video');
    clip.ontoggle = () => { if (!clip.open) video.pause(); };
    clip.querySelectorAll('.seek').forEach(button => {
      button.onclick = () => {
        video.currentTime = Number(button.dataset.seconds);
        video.scrollIntoView({block:'center'});
        video.focus({preventScroll:true});
        video.play().catch(() => inform('Press play or open the MP4 to watch this step.'));
      };
    });
  });
  document.addEventListener('play', event => {
    all('video').forEach(video => { if (video !== event.target) video.pause(); });
  }, true);
  const filter = one('#filter');
  if (filter) {
    const collections = all('.collection');
    const entries = all('.entry').map(el => [el, el.textContent.toLowerCase()]);
    filter.parentElement.hidden = false;
    filter.oninput = () => {
      const words = filter.value.trim().toLowerCase().split(/\s+/);
      let count = 0;
      entries.forEach(([el,text]) => {
        el.hidden = !words.every(word => text.includes(word));
        if (el.hidden) el.querySelector('.clip').open = false;
        else count++;
      });
      collections.forEach(section => {
        section.hidden = !section.querySelector('.entry:not([hidden])');
        one('aside a[href="#'+section.querySelector('h2').id+'"]').hidden = section.hidden;
      });
      filter.parentElement.querySelector('output').textContent = count
        ? count+' of '+entries.length
        : 'No matches. Try “files” or “GPU”.';
    };
    filter.oninput();
  }
  addEventListener('hashchange', revealClip);
  revealClip();

  const headings = all('article h2, article h3');
  const outline = all('aside nav a');
  function scroll() {
    let idx = 0;
    const atEnd = window.innerHeight + scrollY >= doc.scrollHeight - 4;
    headings.forEach((h,i) => { if (h.offsetHeight && (atEnd || h.getBoundingClientRect().top < 150)) idx=i; });
    outline.forEach((a,i) => a.classList.toggle('current',i===idx));
  }
  scroll();
  addEventListener('scroll',scroll,{passive:true});

  function choose(n) {
    const links = all('.hits a');
    if (!links.length) return;
    selected = (n + links.length) % links.length;
    links.forEach((a,i) => a.classList.toggle('selected',i===selected));
    links[selected].scrollIntoView({block:'nearest'});
  }
  function find() {
    const q=search.value.trim().toLowerCase();
    const words=q.split(/\s+/).filter(Boolean);
    const source=window.docsIndex || [];
    const visible = source.map(([page,group,title,path,content]) => {
      const head = title.toLowerCase();
      const meta = (page+' '+group).toLowerCase();
      const text = content.toLowerCase();
      let score = head===q ? 1000 : head.includes(q) ? 80 : 0;
      if (!q) return {page,group,title,path,score:path.includes('#') ? -1 : 1};
      for (const w of words) {
        if (head.includes(w)) score+=25;
        else if (meta.includes(w)) score+=10;
        else if (text.includes(w)) score+=2;
        else return null;
      }
      if (!path.includes('#')) {
        score+=5;
        if (page.toLowerCase()===q) score+=1500;
      }
      return {page,group,title,path,score};
    }).filter(x=>x && x.score>0).sort((a,b)=>b.score-a.score).slice(0,12);
    results.replaceChildren();
    visible.forEach(({page,group,title,path})=>{
      const a=document.createElement('a');
      a.href=home+path;
      const small=document.createElement('small');
      small.textContent=group+' / '+page;
      const label=document.createElement('b');
      label.textContent=title;
      a.append(small,label);
      a.addEventListener('click',()=>dialog.close());
      results.appendChild(a);
    });
    if (!visible.length) {
      const p=document.createElement('p');
      p.textContent='No matching sections. Try “live forks”, “install” or “rollouts”.';
      results.appendChild(p);
    }
    choose(0);
  }
  function openSearch() {
    mobile(false);
    if (options) options.open=false;
    if (!dialog.open) dialog.showModal();
    search.value='';
    find();
    search.focus();
  }
  one('.search').onclick=openSearch;
  search.oninput=find;
  one('.query button').onclick=()=>dialog.close();
  dialog.addEventListener('click',e=>{if(e.target===dialog)dialog.close();});
  document.addEventListener('keydown',e=>{
    if (e.key === 'Escape') {
      if (!dialog.open) { mobile(false); if (options) options.open=false; }
    } else if (((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='k') || (!dialog.open && e.key==='/' && e.target !== filter)) {
      e.preventDefault(); openSearch();
    } else if (dialog.open && (e.key==='ArrowDown'||e.key==='ArrowUp')) {
      e.preventDefault();choose(selected+(e.key==='ArrowDown'?1:-1));
    } else if (dialog.open && e.target===search && e.key==='Enter') {
      e.preventDefault();one('.hits a.selected')?.click();
    }
  });
})();
