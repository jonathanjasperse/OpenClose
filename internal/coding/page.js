// Runs inside a page the AI looks at with open_page. It describes the page
// as plain lines, numbers what can be clicked or typed into, and keeps those
// elements so click_page and type_page can find them again. It changes
// nothing on the page.
(() => {
  if (window.__oc) return;
  const oc = {};
  const clean = (s, n) => {
    s = String(s ?? '').replace(/\s+/g, ' ').trim();
    return n && s.length > n ? s.slice(0, n - 1) + '…' : s;
  };
  const quote = (s) => '"' + s.replace(/"/g, "'") + '"';
  const tagOf = (el) => el.tagName.toLowerCase();
  const roleOf = (el) => (el.getAttribute('role') || '').toLowerCase();
  const shown = (el) => el.checkVisibility({ visibilityProperty: true, opacityProperty: true });

  const roles = {
    button: 'button', link: 'link', checkbox: 'checkbox', radio: 'option button', tab: 'tab', menuitem: 'menu item',
    menuitemcheckbox: 'menu item', menuitemradio: 'menu item', switch: 'switch', option: 'option', textbox: 'text field',
    combobox: 'dropdown', searchbox: 'search field', slider: 'slider', spinbutton: 'number field', treeitem: 'item',
  };

  function nameOf(el) {
    const aria = el.getAttribute('aria-label');
    if (aria && clean(aria)) return clean(aria, 80);
    const by = el.getAttribute('aria-labelledby');
    if (by) {
      const t = by.split(/\s+/).map((id) => document.getElementById(id)).filter(Boolean).map((e) => e.innerText).join(' ');
      if (clean(t)) return clean(t, 80);
    }
    const tag = tagOf(el);
    if (tag === 'input' || tag === 'textarea' || tag === 'select') {
      const type = (el.type || '').toLowerCase();
      if (['submit', 'button', 'reset'].includes(type) && el.value) return clean(el.value, 80);
      const labels = el.labels ? [...el.labels].map((l) => l.innerText).join(' ') : '';
      if (clean(labels)) return clean(labels, 80);
      return clean(el.placeholder || el.title || el.name || '', 80);
    }
    let t = clean(el.innerText, 80);
    if (!t) {
      const img = el.querySelector('img[alt]');
      t = clean(img ? img.alt : el.title || (el.querySelector('svg title') || {}).textContent || '', 80);
    }
    return t;
  }

  function kindOf(el) {
    const tag = tagOf(el);
    const role = roleOf(el);
    if (roles[role]) return roles[role];
    if (tag === 'a') return 'link';
    if (tag === 'select') return 'dropdown';
    if (tag === 'textarea') return 'text box';
    if (tag === 'input') {
      const t = (el.type || 'text').toLowerCase();
      const kinds = {
        checkbox: 'checkbox', radio: 'option button', submit: 'button', button: 'button', reset: 'button', image: 'button',
        range: 'slider', file: 'file picker', color: 'colour picker', password: 'password field', text: 'text field',
      };
      return kinds[t] || t + ' field';
    }
    if (el.isContentEditable) return 'editable text';
    return 'button';
  }

  function clickable(el, style) {
    const tag = tagOf(el);
    if (tag === 'a') return el.hasAttribute('href') || el.hasAttribute('onclick');
    if (['button', 'select', 'textarea', 'summary'].includes(tag)) return true;
    if (tag === 'input') return el.type !== 'hidden';
    if (roles[roleOf(el)]) return true;
    if (el.isContentEditable) return !(el.parentElement && el.parentElement.isContentEditable);
    if (el.hasAttribute('onclick')) return true;
    // Clickable elements made from plain ones usually show a pointing hand.
    return tag !== 'label' && style.cursor === 'pointer' && !!el.parentElement && getComputedStyle(el.parentElement).cursor !== 'pointer';
  }

  function describe(el, n) {
    const tag = tagOf(el);
    const type = (el.type || '').toLowerCase();
    let s = (n ? '[' + n + '] ' : '') + kindOf(el);
    const name = nameOf(el);
    if (name) s += ' ' + quote(name);
    if (tag === 'a') {
      const h = el.getAttribute('href');
      if (h && !h.startsWith('javascript:')) {
        try {
          const u = new URL(h, location.href);
          s += ' → ' + (u.origin === location.origin ? u.pathname + u.search + u.hash : u.href);
        } catch {}
      }
    }
    if (tag === 'input' || tag === 'textarea') {
      if (type === 'checkbox' || type === 'radio') s += el.checked ? ' (checked)' : ' (not checked)';
      else if (type === 'password') s += el.value ? ' = ' + '•'.repeat(Math.min(el.value.length, 8)) : ' (empty)';
      else if (!['submit', 'button', 'reset', 'image', 'file'].includes(type)) s += el.value ? ' = ' + quote(clean(el.value, 120)) : ' (empty)';
    }
    if (tag === 'select') {
      const chosen = el.selectedOptions && el.selectedOptions[0];
      if (chosen) s += ' = ' + quote(clean(chosen.text, 60));
      const opts = [...el.options].slice(0, 8).map((o) => clean(o.text, 30));
      if (opts.length) s += ' (choices: ' + opts.join(', ') + (el.options.length > 8 ? ', …' : '') + ')';
    }
    const role = roleOf(el);
    if (['checkbox', 'switch', 'radio', 'menuitemcheckbox', 'menuitemradio'].includes(role)) {
      s += el.getAttribute('aria-checked') === 'true' ? ' (checked)' : ' (not checked)';
    }
    if (el.hasAttribute('aria-expanded')) s += el.getAttribute('aria-expanded') === 'true' ? ' (open)' : ' (closed)';
    if (el.getAttribute('aria-selected') === 'true' || el.getAttribute('aria-current')) s += ' (current)';
    if (el.disabled || el.getAttribute('aria-disabled') === 'true') s += ' (disabled)';
    return s;
  }

  // view describes the page in at most budget characters.
  oc.view = (budget) => {
    const els = [];
    const lines = [];
    let size = 0;
    let full = false;
    let line = '';
    const add = (s) => {
      if (full) return;
      if (size + s.length > budget) {
        full = true;
        return;
      }
      lines.push(s);
      size += s.length + 1;
    };
    const flush = () => {
      const t = line.replace(/^(- |\| )+$/, '').trim();
      if (t) add(t);
      line = '';
    };
    const put = (t) => {
      if (!t) return;
      if (line && !/[\s(]$/.test(line)) line += ' ';
      line += t;
    };
    const walk = (node) => {
      for (const child of node.childNodes) {
        if (full) return;
        if (child.nodeType === 3) {
          const t = clean(child.textContent);
          if (t && child.parentElement && shown(child.parentElement)) put(t);
          continue;
        }
        if (child.nodeType !== 1) continue;
        const el = child;
        const tag = tagOf(el);
        if (['script', 'style', 'noscript', 'template', 'head', 'meta', 'link', 'svg'].includes(tag)) continue;
        if (el.getAttribute('aria-hidden') === 'true') continue;
        const style = getComputedStyle(el);
        if (style.display === 'none') continue;
        const visible = shown(el);
        const cell = style.display === 'table-cell';
        const block = !style.display.startsWith('inline') && style.display !== 'contents' && !cell;
        if (visible && clickable(el, style)) {
          els.push(el);
          if (block) flush();
          put(describe(el, els.length));
          if (block) flush();
          // Its text is in its name, but controls inside it still count.
          if (el.querySelector('a[href],button,input,select,textarea,[role]')) walk(el);
          continue;
        }
        if (/^h[1-6]$/.test(tag)) {
          if (visible) {
            flush();
            add('#'.repeat(+tag[1]) + ' ' + clean(el.innerText, 200));
          }
          continue;
        }
        if (tag === 'img') {
          if (visible) put(el.alt ? 'picture ' + quote(clean(el.alt, 80)) : 'picture');
          continue;
        }
        if (tag === 'iframe') {
          if (visible) {
            flush();
            add('(an embedded frame, not described)');
          }
          continue;
        }
        if (tag === 'br' || tag === 'hr') {
          flush();
          continue;
        }
        if (block) flush();
        if (tag === 'li') line = '- ';
        if (cell && line.trim()) line += ' |';
        if (el.shadowRoot) walk(el.shadowRoot);
        walk(el);
        if (block) flush();
      }
    };
    walk(document.body || document.documentElement);
    flush();
    oc.els = els;
    const doc = document.documentElement;
    return {
      title: document.title, url: location.href, lines: lines.join('\n'), cut: full, count: els.length,
      height: Math.max(doc.scrollHeight, document.body ? document.body.scrollHeight : 0),
      view: innerHeight, width: innerWidth, x: scrollX, y: scrollY,
    };
  };

  // find locates what to click or type into: a number from the last view,
  // or text. It scrolls it into view and says where its middle is.
  oc.find = (target) => {
    const els = oc.els || [];
    const t = clean(target);
    const num = /^\[?(\d+)\]?$/.exec(t);
    let i = -1;
    if (num) {
      i = +num[1] - 1;
    } else {
      const want = t.toLowerCase();
      const names = els.map((e) => (e && e.isConnected ? nameOf(e).toLowerCase() : null));
      i = names.findIndex((n) => n === want);
      if (i < 0) i = names.findIndex((n) => n && n.includes(want));
      if (i < 0) {
        // Anything else on the page that shows the text.
        let best = null;
        for (const e of document.querySelectorAll('body *')) {
          if (!shown(e)) continue;
          const txt = clean(e.innerText).toLowerCase();
          if (txt === want || (txt.includes(want) && txt.length <= want.length + 40)) {
            if (!best || best.contains(e)) best = e;
          }
        }
        if (best) {
          els.push(best);
          oc.els = els;
          i = els.length - 1;
        }
      }
    }
    const el = els[i];
    if (!el || !el.isConnected) return { ok: false, number: !!num, count: els.length };
    el.scrollIntoView({ block: 'center', inline: 'center' });
    const r = el.getBoundingClientRect();
    const x = r.left + r.width / 2;
    const y = r.top + r.height / 2;
    const top = document.elementFromPoint(x, y);
    const covered = top && top !== el && !el.contains(top) && !top.contains(el) ? describe(top, 0) : '';
    const file = tagOf(el) === 'input' && (el.type || '').toLowerCase() === 'file';
    return { ok: true, n: i + 1, desc: describe(el, i + 1), x, y, covered, tag: tagOf(el), file, size: r.width * r.height };
  };

  // prepare focuses a field and selects what is in it, so typing replaces it.
  oc.prepare = (n) => {
    const el = (oc.els || [])[n - 1];
    if (!el) return 'missing';
    el.focus();
    if ((tagOf(el) === 'input' || tagOf(el) === 'textarea') && typeof el.select === 'function') {
      try {
        el.select();
      } catch {}
      return 'field';
    }
    if (el.isContentEditable) {
      const r = document.createRange();
      r.selectNodeContents(el);
      const sel = getSelection();
      sel.removeAllRanges();
      sel.addRange(r);
      return 'field';
    }
    return tagOf(el) === 'select' ? 'select' : 'other';
  };

  // choose picks an option in a dropdown, the way a person would.
  oc.choose = (n, text) => {
    const el = (oc.els || [])[n - 1];
    if (!el || tagOf(el) !== 'select') return '';
    const want = clean(text).toLowerCase();
    const opts = [...el.options];
    const opt = opts.find((o) => clean(o.text).toLowerCase() === want || o.value.toLowerCase() === want) ||
      opts.find((o) => clean(o.text).toLowerCase().includes(want));
    if (!opt) return '';
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(el, opt.value);
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
    return clean(opt.text);
  };

  const hex = (c) => {
    const m = /rgba?\(([^)]+)\)/.exec(c || '');
    if (!m) return c;
    const p = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
    const h = (v) => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, '0');
    let s = '#' + h(p[0]) + h(p[1]) + h(p[2]);
    if (p.length > 3 && p[3] < 1) s += h(p[3] * 255);
    return s;
  };
  const short = (el) => {
    let s = tagOf(el);
    if (el.id) s += '#' + el.id;
    const cls = typeof el.className === 'string' ? el.className.trim().split(/\s+/).filter(Boolean).slice(0, 3) : [];
    if (cls.length) s += '.' + cls.join('.');
    return s;
  };
  const backdrop = (el) => {
    for (let e = el; e && e.nodeType === 1; e = e.parentElement) {
      const s = getComputedStyle(e);
      const from = e === el ? '' : ' (from ' + short(e) + ')';
      if (s.backgroundImage && s.backgroundImage !== 'none') return 'an image or gradient' + from + ': ' + clean(s.backgroundImage, 80);
      const c = s.backgroundColor;
      if (c && c !== 'transparent' && !/^rgba\(.*,\s*0\)$/.test(c)) return hex(c) + from;
    }
    return 'white (nothing set, so the browser default)';
  };

  // inspect describes up to five elements that match a CSS selector, or
  // else that show the text.
  oc.inspect = (query) => {
    let found = [];
    let how = 'selector';
    try {
      found = [...document.querySelectorAll(query)];
    } catch {}
    if (!found.length) {
      how = 'text';
      const want = clean(query).toLowerCase();
      for (const e of document.querySelectorAll('body *')) {
        if ([...e.childNodes].some((n) => n.nodeType === 3 && clean(n.textContent).toLowerCase().includes(want))) found.push(e);
      }
    }
    if (!found.length) return 'Nothing on the page matches ' + quote(clean(query)) + ' as a CSS selector or as text.';
    const out = [(how === 'selector' ? 'Elements matching ' : 'Elements showing ') + quote(clean(query)) + ': ' + found.length + (found.length > 5 ? ', the first 5:' : ':')];
    found.slice(0, 5).forEach((el, i) => {
      const s = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      let state = 'shown';
      if (s.display === 'none') state = 'hidden (display: none)';
      else if (s.visibility !== 'visible') state = 'hidden (visibility: ' + s.visibility + ')';
      else if (+s.opacity === 0) state = 'invisible (opacity 0)';
      else if (!shown(el)) state = 'hidden by a parent';
      else if (r.width === 0 || r.height === 0) state = 'shown but with no size';
      else if (r.bottom < 0 || r.right < 0 || r.left > innerWidth) state = 'shown, off the side of the page';
      const text = clean(el.innerText, 50);
      const bits = [
        (i + 1) + '. ' + short(el) + (text ? ' ' + quote(text) : '') + ': ' + state + ', ' + Math.round(r.width) + '×' + Math.round(r.height) +
          ' at ' + Math.round(r.left + scrollX) + ',' + Math.round(r.top + scrollY) + '.',
        'Text ' + hex(s.color) + ' on ' + backdrop(el) + '.',
        'Font ' + s.fontSize + ' ' + clean(s.fontFamily.split(',')[0]) + ', weight ' + s.fontWeight + (s.fontStyle !== 'normal' ? ', ' + s.fontStyle : '') + '.',
      ];
      if (+s.opacity < 1) bits.push('Opacity ' + s.opacity + '.');
      if (/flex|grid/.test(s.display)) bits.push('Display ' + s.display + (s.gap && s.gap !== 'normal' ? ', gap ' + s.gap : '') + '.');
      if (s.padding !== '0px') bits.push('Padding ' + s.padding + '.');
      if (s.margin !== '0px') bits.push('Margin ' + s.margin + '.');
      if (parseFloat(s.borderTopWidth) > 0 || parseFloat(s.borderBottomWidth) > 0) {
        bits.push('Border ' + s.borderTopWidth + ' ' + s.borderTopStyle + ' ' + hex(s.borderTopColor) + '.');
      }
      if (s.borderRadius !== '0px') bits.push('Rounded corners ' + s.borderRadius + '.');
      if (s.boxShadow !== 'none') bits.push('Shadow ' + clean(s.boxShadow, 60) + '.');
      out.push(bits.join(' '));
    });
    return out.join('\n');
  };

  // settle waits until the page stops changing for a moment.
  oc.settle = () => new Promise((resolve) => {
    let timer = 0;
    const done = () => {
      observer.disconnect();
      resolve(true);
    };
    const observer = new MutationObserver(() => {
      clearTimeout(timer);
      timer = setTimeout(done, 350);
    });
    observer.observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
    timer = setTimeout(done, 350);
    setTimeout(done, 4000);
  });

  Object.defineProperty(window, '__oc', { value: oc, enumerable: false });
})();
