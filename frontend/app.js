(function() {
  // ── SVG icons ──────────────────────────────────────────────────
  // Single source of truth for every icon in the app (UI chrome +
  // admonition markers). Unified 16x16 stroke-based visual language.
  var ICONS = {
    copy:  '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M3.5 10.5h-1a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h7a1 1 0 0 1 1 1v1"/></svg>',
    check: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="3.5 8.5 6.5 11.5 12.5 4.5"/></svg>',
    toc:   '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 4h11M2.5 8h11M2.5 12h7"/></svg>',
    close: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3l10 10M13 3L3 13"/></svg>',

    // Theme mode icons
    sun:    '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="3"/><path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5M3.4 3.4l1.05 1.05M11.55 11.55l1.05 1.05M12.6 3.4l-1.05 1.05M4.45 11.55L3.4 12.6"/></svg>',
    moon:   '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M13.5 9.6A5.75 5.75 0 0 1 6.4 2.5a5.75 5.75 0 1 0 7.1 7.1Z"/></svg>',
    system: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="2.5" width="12" height="8.5" rx="1.5"/><path d="M5.5 13.5h5M8 11v2.5"/></svg>',

    // Admonition markers
    note:      '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="6.5"/><path d="M8 10.5v-3.25"/><path d="M8 5.5h.01"/></svg>',
    tip:       '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M6 14.5h4"/><path d="M6.5 12.5h3"/><path d="M8 1.5a4.5 4.5 0 0 0-2.4 8.31c.44.28.9.9.9 1.44v.25h3v-.25c0-.53.46-1.16.9-1.44A4.5 4.5 0 0 0 8 1.5Z"/></svg>',
    important: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 2.5h13v9h-8l3 3v-3h-2Z"/><path d="M8 5.25v3"/><path d="M8 10.5h.01"/></svg>',
    warning:   '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M8.02 1.85a.6.6 0 0 1 1.03 0l6.1 10.6a.6.6 0 0 1-.52.9H2.44a.6.6 0 0 1-.52-.9Z"/><path d="M8 6.25v3"/><path d="M8 11.5h.01"/></svg>',
    caution:   '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M5 1.5h6l3.5 3.5v6L11 14.5H5L1.5 11v-6Z"/><path d="M8 5.25v3"/><path d="M8 10.5h.01"/></svg>'
  };

  function injectStaticIcons() {
    var toc = document.getElementById('folio-toc-toggle');
    var close = document.getElementById('folio-toc-close');
    if (toc) toc.innerHTML = ICONS.toc;
    if (close) close.innerHTML = ICONS.close;
  }
  injectStaticIcons();

  // ── Theme management (System / Light / Dark) ─────────────────
  var THEME_STORAGE_KEY = 'folio-theme';
  var THEME_CYCLE = ['system', 'light', 'dark'];
  var themeToggleEl = document.getElementById('folio-theme-toggle');
  var hljsLightLink = document.getElementById('hljs-light');
  var hljsDarkLink = document.getElementById('hljs-dark');
  var darkMediaQuery = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;

  function getSavedTheme() {
    try {
      var v = localStorage.getItem(THEME_STORAGE_KEY);
      if (v === 'light' || v === 'dark' || v === 'system') return v;
    } catch (e) {}
    return 'system';
  }

  function isEffectiveDark(mode) {
    if (mode === 'dark') return true;
    if (mode === 'light') return false;
    return !!(darkMediaQuery && darkMediaQuery.matches);
  }

  function applyTheme(mode, rerenderDiagrams) {
    var root = document.documentElement;
    if (mode === 'light' || mode === 'dark') {
      root.setAttribute('data-theme', mode);
    } else {
      root.removeAttribute('data-theme');
    }

    // Keep highlight.js stylesheets aligned with manual/system theme.
    if (hljsLightLink && hljsDarkLink) {
      if (mode === 'light') {
        hljsLightLink.media = 'all';
        hljsDarkLink.media = 'not all';
      } else if (mode === 'dark') {
        hljsLightLink.media = 'not all';
        hljsDarkLink.media = 'all';
      } else {
        hljsLightLink.media = '(prefers-color-scheme: light)';
        hljsDarkLink.media = '(prefers-color-scheme: dark)';
      }
    }

    if (themeToggleEl) {
      var icon = mode === 'light' ? ICONS.sun : (mode === 'dark' ? ICONS.moon : ICONS.system);
      var label = mode === 'light' ? 'Theme: Light (click for Dark)'
        : (mode === 'dark' ? 'Theme: Dark (click for System)'
        : 'Theme: System (click for Light)');
      themeToggleEl.innerHTML = icon;
      themeToggleEl.title = label;
      themeToggleEl.setAttribute('aria-label', label);
    }

    initMermaid();
    if (rerenderDiagrams) {
      rerenderExistingMermaid(contentEl);
    }
  }

  var currentThemeMode = getSavedTheme();
  applyTheme(currentThemeMode, false);

  if (themeToggleEl) {
    themeToggleEl.addEventListener('click', function() {
      var idx = THEME_CYCLE.indexOf(currentThemeMode);
      currentThemeMode = THEME_CYCLE[(idx + 1) % THEME_CYCLE.length];
      try { localStorage.setItem(THEME_STORAGE_KEY, currentThemeMode); } catch (e) {}
      applyTheme(currentThemeMode, true);
    });
  }

  if (darkMediaQuery && darkMediaQuery.addEventListener) {
    darkMediaQuery.addEventListener('change', function() {
      if (currentThemeMode === 'system') {
        applyTheme('system', true);
      }
    });
  }

  // ── WebSocket connection ──────────────────────────────────────
  // RFC 6455 application-level close code matching protocol.CloseBufferClosed.
  var CLOSE_BUFFER_CLOSED = 4000;
  var rawBufnr = new URLSearchParams(location.search).get("bufnr") || "1";
  var bufnr = /^\d+$/.test(rawBufnr) ? rawBufnr : "1";
  var protocol = location.protocol === "https:" ? "wss:" : "ws:";
  var wsUrl = protocol + "//" + location.host + "/ws/?bufnr=" + bufnr;
  var ws;
  var contentEl = document.getElementById("content");
  var overlayEl = document.getElementById("folio-overlay");
  var statusTextEl = document.getElementById("folio-status-text");
  var statusDotEl = document.getElementById("folio-dot");
  var lightboxEl = document.getElementById("folio-lightbox");
  var lightboxImg = document.getElementById("folio-lightbox-img");
  var currentScrollLine = null;
  var reconnectDelay = 1000;

  function connect() {
    ws = new WebSocket(wsUrl);
    ws.onopen = function() {
      overlayEl.classList.remove("disconnected");
      statusTextEl.textContent = "folio · connected (buf " + bufnr + ")";
      statusDotEl.classList.add("connected");
      reconnectDelay = 1000;
    };
    ws.onmessage = function(ev) {
      try {
        var msg = JSON.parse(ev.data);
        handleMessage(msg);
      } catch (e) {
        console.error("folio: failed to parse message", e);
      }
    };
    ws.onclose = function(ev) {
      statusDotEl.classList.remove("connected");
      if (ev && ev.code === CLOSE_BUFFER_CLOSED) {
        overlayEl.textContent = "Preview closed for this buffer.";
        overlayEl.classList.add("disconnected");
        statusTextEl.textContent = "folio · closed (buf " + bufnr + ")";
        return;
      }
      overlayEl.textContent = "Disconnected — Neovim session ended.";
      overlayEl.classList.add("disconnected");
      statusTextEl.textContent = "folio · disconnected";
      reconnectDelay = Math.min(reconnectDelay * 2, 30000);
      setTimeout(connect, reconnectDelay);
    };
    ws.onerror = function() {
      ws.close();
    };
  }

  // ── Browser tab title ────────────────────────────────────────
  var DEFAULT_TITLE = document.title;
  var currentTitleFilename = null;
  function updateTitle(filename) {
    filename = filename || "";
    if (filename === currentTitleFilename) return;
    currentTitleFilename = filename;
    document.title = filename ? filename + " — folio" : DEFAULT_TITLE;
  }

  // ── Preserve <details> open state across live re-renders ─────
  function snapshotDetailsState(root) {
    var openKeys = Object.create(null);
    var seen = Object.create(null);
    root.querySelectorAll('details').forEach(function(d) {
      var summary = d.querySelector(':scope > summary');
      var label = summary ? summary.textContent.trim() : '';
      var idx = seen[label] || 0;
      seen[label] = idx + 1;
      if (d.hasAttribute('open')) {
        openKeys[label + '\x00' + idx] = true;
      }
    });
    return openKeys;
  }

  function restoreDetailsState(root, openKeys) {
    var seen = Object.create(null);
    root.querySelectorAll('details').forEach(function(d) {
      var summary = d.querySelector(':scope > summary');
      var label = summary ? summary.textContent.trim() : '';
      var idx = seen[label] || 0;
      seen[label] = idx + 1;
      if (openKeys[label + '\x00' + idx]) {
        d.setAttribute('open', '');
      }
    });
  }

  function handleMessage(msg) {
    switch (msg.type) {
      case "render":
        updateTitle(msg.filename);
        if (typeof msg.html === 'string') {
          var openDetails = snapshotDetailsState(contentEl);
          currentScrollLine = null;
          var safeHtml = (typeof DOMPurify !== 'undefined')
            ? DOMPurify.sanitize(msg.html, { ADD_ATTR: ['id'] })
            : msg.html;
          contentEl.innerHTML = safeHtml;
          restoreDetailsState(contentEl, openDetails);
          window.enhanceContent(contentEl);
        }
        if (msg.scroll_to_line) {
          scrollToLine(msg.scroll_to_line);
        }
        break;
      case "scroll":
        if (msg.scroll_to_line) {
          scrollToLine(msg.scroll_to_line);
        }
        break;
    }
  }

  // ── Post-render enhancements ─────────────────────────────────
  window.enhanceContent = function enhanceContent(root) {
    var steps = [
      rewriteAssetUrls, renderMermaidDiagrams, addCopyButtons, highlightCode,
      processAdmonitions, wrapTables, markTaskListItems, renderMath,
      attachImageLightbox, buildTOC, addHeadingAnchors
    ];
    for (var i = 0; i < steps.length; i++) {
      try { steps[i](root); }
      catch (e) { console.warn('folio: enhancement step failed:', e); }
    }
  };

  // ── Heading hover anchor links ──────────────────────────────
  function addHeadingAnchors(root) {
    root.querySelectorAll('h1[id], h2[id], h3[id], h4[id]').forEach(function(h) {
      if (h.querySelector('.folio-heading-anchor')) return;
      var a = document.createElement('a');
      a.className = 'folio-heading-anchor';
      a.href = '#' + h.id;
      a.textContent = '#';
      a.setAttribute('aria-label', 'Link to section');
      a.addEventListener('click', function(e) {
        e.preventDefault();
        navigateToHeading(h);
      });
      h.insertBefore(a, h.firstChild);
    });
  }

  // ── Asset URL rewriting ─────────────────────────────────────
  function rewriteAssetUrls(root) {
    root.querySelectorAll("img[src]").forEach(function(img) {
      var src = img.getAttribute("src");
      if (src && !/^(https?:|data:|blob:|#|\/)/i.test(src)) {
        img.src = "/files/" + bufnr + "/" + src;
      }
    });
  }

  // ── Code copy buttons ───────────────────────────────────────
  function addCopyButtons(root) {
    root.querySelectorAll('pre > code').forEach(function(code) {
      var pre = code.parentElement;
      if (pre.querySelector('.folio-copy-btn')) return;
      var btn = document.createElement('button');
      btn.className = 'folio-copy-btn';
      btn.title = 'Copy code';
      btn.setAttribute('aria-label', 'Copy code');
      btn.innerHTML = ICONS.copy;
      btn.addEventListener('click', function() {
        var text = code.textContent;
        navigator.clipboard.writeText(text).then(function() {
          btn.innerHTML = ICONS.check;
          btn.classList.add('copied');
          setTimeout(function() {
            btn.innerHTML = ICONS.copy;
            btn.classList.remove('copied');
          }, 2000);
        });
      });
      pre.appendChild(btn);
    });
  }

  // ── Syntax highlighting ─────────────────────────────────────
  function highlightCode(root) {
    if (typeof hljs === 'undefined') return;
    root.querySelectorAll('pre code[class*="language-"]').forEach(function(el) {
      if (el.classList.contains('language-mermaid')) return;
      hljs.highlightElement(el);
    });
  }

  // ── GitHub-flavored admonitions ─────────────────────────────
  function processAdmonitions(root) {
    root.querySelectorAll('blockquote').forEach(function(bq) {
      var firstP = bq.querySelector(':scope > p');
      if (!firstP) return;
      var text = firstP.innerHTML;
      var match = text.match(/^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]*<br\s*\/?>\s*|\s*)/i);
      if (!match) return;
      var type = match[1].toLowerCase();
      bq.classList.add('admonition-' + type);
      var icon = ICONS[type] || '';
      var titleDiv = document.createElement('div');
      titleDiv.className = 'admonition-title';
      titleDiv.innerHTML = icon + ' ' + type.charAt(0).toUpperCase() + type.slice(1);
      firstP.innerHTML = text.replace(match[0], '');
      if (firstP.innerHTML.trim() === '') {
        firstP.remove();
      }
      bq.insertBefore(titleDiv, bq.firstChild);
    });
  }

  // ── Table wrapper for responsive scroll ─────────────────────
  function wrapTables(root) {
    root.querySelectorAll('table').forEach(function(table) {
      if (table.parentElement.classList.contains('table-wrapper')) return;
      var wrapper = document.createElement('div');
      wrapper.className = 'table-wrapper';
      table.parentElement.insertBefore(wrapper, table);
      wrapper.appendChild(table);
    });
  }

  // ── Task list item styling ──────────────────────────────────
  function markTaskListItems(root) {
    root.querySelectorAll('li > input[type="checkbox"]').forEach(function(cb) {
      cb.parentElement.classList.add('task-list-item');
      cb.setAttribute('disabled', '');
    });
  }

  // ── Mermaid diagram rendering (palette-synced base theme) ───
  function readCssVar(name, fallback) {
    var val = getComputedStyle(document.documentElement).getPropertyValue(name);
    return (val && val.trim()) ? val.trim() : fallback;
  }

  function initMermaid() {
    if (typeof mermaid === 'undefined') return;
    try {
      var dark = isEffectiveDark(currentThemeMode);
      var bg1 = readCssVar('--bg1', dark ? '#1a1917' : '#faf9f5');
      var bg2 = readCssVar('--bg2', dark ? '#22211e' : '#f1efe7');
      var tx1 = readCssVar('--tx1', dark ? '#e5e2d9' : '#1f1e1b');
      var tx2 = readCssVar('--tx2', dark ? '#a29c90' : '#5b574f');
      var ui1 = readCssVar('--ui1', dark ? '#2f2d28' : '#e4e0d5');
      var ui2 = readCssVar('--ui2', dark ? '#444039' : '#cbc5b7');
      var ax1 = readCssVar('--ax1', dark ? '#7ca6c4' : '#2d5a7b');
      var fontSans = readCssVar('--font-sans', 'sans-serif');

      // Muted earthy pigment palette for pie slices (paper-print tones, never neon)
      var pieColors = dark
        ? ['#7ca6c4', '#79ab89', '#d4a158', '#a88fc0', '#d4766c', '#73a8a8', '#c2b086', '#949aa3']
        : ['#2d5a7b', '#3b6b4c', '#966122', '#644b78', '#9b3b33', '#3b7375', '#7b6b46', '#5e646e'];

      mermaid.initialize({
        startOnLoad: false,
        theme: 'base',
        themeVariables: {
          darkMode: dark,
          background: bg1,
          fontFamily: fontSans,
          fontSize: '14px',
          primaryColor: bg2,
          primaryTextColor: tx1,
          primaryBorderColor: ui2,
          secondaryColor: bg1,
          secondaryTextColor: tx1,
          secondaryBorderColor: ui2,
          tertiaryColor: bg2,
          tertiaryTextColor: tx2,
          tertiaryBorderColor: ui2,
          lineColor: tx2,
          textColor: tx1,
          mainBkg: bg2,
          nodeBorder: ui2,
          clusterBkg: bg1,
          clusterBorder: ui2,
          edgeLabelBackground: bg1,
          actorBkg: bg2,
          actorBorder: ui2,
          actorTextColor: tx1,
          signalColor: tx2,
          signalTextColor: tx1,

          // Gantt
          gridColor: ui1,
          sectionBkgColor: bg2,
          altSectionBkgColor: bg1,
          sectionBkgColor2: bg2,
          taskBkgColor: dark ? '#2d2b26' : '#e8e4da',
          taskBorderColor: ui2,
          taskTextColor: tx1,
          taskTextDarkColor: tx1,
          taskTextOutsideColor: tx2,
          doneTaskBkgColor: bg2,
          doneTaskBorderColor: ui2,
          activeTaskBkgColor: ax1,
          activeTaskBorderColor: ax1,
          todayLineColor: ax1,

          // Pie chart
          pie1: pieColors[0],
          pie2: pieColors[1],
          pie3: pieColors[2],
          pie4: pieColors[3],
          pie5: pieColors[4],
          pie6: pieColors[5],
          pie7: pieColors[6],
          pie8: pieColors[7],
          pieTitleTextColor: tx1,
          pieSectionTextColor: dark ? '#1a1917' : '#faf9f5',
          pieLegendTextColor: tx1,
          pieStrokeColor: bg1,
          pieStrokeWidth: '2px',
          pieOuterStrokeWidth: '1px',
          pieOuterStrokeColor: ui1,
          pieOpacity: '0.9'
        }
      });
    } catch (e) {}
  }

  function runMermaidNodes(nodes) {
    if (typeof mermaid === 'undefined' || nodes.length === 0) return;
    try {
      var result = mermaid.run({ nodes: nodes });
      if (result && typeof result.catch === 'function') {
        result.catch(function(e) { console.warn('Mermaid error:', e); });
      }
    } catch (e) {
      console.warn('Mermaid error:', e);
    }
  }

  function renderMermaidDiagrams(root) {
    if (typeof mermaid === 'undefined') return;
    var candidates = root.querySelectorAll('pre code[class*="language-mermaid"]');
    if (candidates.length === 0) return;
    var toRender = [];
    candidates.forEach(function(code) {
      var pre = code.parentElement;
      var div = document.createElement('div');
      div.className = 'mermaid';
      var srcLine = pre.getAttribute('data-source-line');
      if (srcLine) div.setAttribute('data-source-line', srcLine);
      var src = code.textContent;
      div.dataset.mermaidSrc = src;
      div.textContent = src;
      pre.parentElement.replaceChild(div, pre);
      toRender.push(div);
    });
    runMermaidNodes(toRender);
  }

  function rerenderExistingMermaid(root) {
    if (!root || typeof mermaid === 'undefined') return;
    var nodes = [];
    root.querySelectorAll('.mermaid').forEach(function(div) {
      if (!div.dataset.mermaidSrc) return;
      div.removeAttribute('data-processed');
      div.textContent = div.dataset.mermaidSrc;
      nodes.push(div);
    });
    runMermaidNodes(nodes);
  }

  // ── KaTeX math rendering ────────────────────────────────────
  function renderMath(root) {
    if (typeof renderMathInElement === 'undefined') return;
    try {
      var dollarOpts = {
        delimiters: [
          {left: '$$', right: '$$', display: true},
          {left: '$', right: '$', display: false}
        ],
        throwOnError: false
      };
      root.querySelectorAll('.folio-math-block, .folio-math-inline').forEach(function(el) {
        renderMathInElement(el, dollarOpts);
      });

      renderMathInElement(root, {
        delimiters: [
          {left: '\\[', right: '\\]', display: true},
          {left: '\\(', right: '\\)', display: false}
        ],
        throwOnError: false
      });
    } catch (e) { console.warn('KaTeX render error:', e); }
  }

  // ── Image lightbox ──────────────────────────────────────────
  function attachImageLightbox(root) {
    root.querySelectorAll('img').forEach(function(img) {
      img.addEventListener('click', function(e) {
        e.preventDefault();
        lightboxImg.src = img.src;
        lightboxEl.classList.add('active');
      });
    });
  }
  lightboxEl.addEventListener('click', function() {
    lightboxEl.classList.remove('active');
    lightboxImg.src = '';
  });
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Escape' && lightboxEl.classList.contains('active')) {
      lightboxEl.classList.remove('active');
      lightboxImg.src = '';
    }
  });

  // ── Table of Contents (TOC) ──────────────────────────────────
  var tocToggleEl = document.getElementById('folio-toc-toggle');
  var tocPanelEl = document.getElementById('folio-toc-panel');
  var tocListEl = document.getElementById('folio-toc-list');
  var tocBackdropEl = document.getElementById('folio-toc-backdrop');
  var tocCloseEl = document.getElementById('folio-toc-close');
  var tocLinks = [];
  var tocHeadings = [];
  var tocScrollRaf = null;

  function buildTOC(root) {
    var headings = Array.prototype.slice.call(
      root.querySelectorAll('h1[id], h2[id], h3[id], h4[id], h5[id], h6[id]')
    );

    if (headings.length === 0) {
      tocToggleEl.classList.remove('visible');
      closeTOC();
      tocListEl.innerHTML = '';
      tocLinks = [];
      tocHeadings = [];
      return;
    }

    var minLevel = 6;
    headings.forEach(function(h) {
      var lvl = parseInt(h.tagName.substring(1), 10);
      if (lvl < minLevel) minLevel = lvl;
    });

    var frag = document.createDocumentFragment();
    tocLinks = [];
    tocHeadings = headings;

    headings.forEach(function(h) {
      var lvl = parseInt(h.tagName.substring(1), 10);
      var li = document.createElement('li');
      var a = document.createElement('a');
      a.href = '#' + h.id;
      a.textContent = h.textContent;
      a.title = h.textContent;
      a.setAttribute('data-toc-level', String(Math.max(1, lvl - minLevel + 1)));
      a.setAttribute('data-toc-target', h.id);
      a.addEventListener('click', function(e) {
        e.preventDefault();
        navigateToHeading(h);
      });
      li.appendChild(a);
      frag.appendChild(li);
      tocLinks.push(a);
    });

    tocListEl.innerHTML = '';
    tocListEl.appendChild(frag);
    tocToggleEl.classList.add('visible');
    updateActiveTOCEntry();
  }

  function navigateToHeading(h) {
    history.replaceState(null, '', '#' + h.id);
    var rect = h.getBoundingClientRect();
    var targetTop = rect.top + window.pageYOffset - (window.innerHeight * 0.05);
    window.scrollTo({ top: Math.max(0, targetTop), behavior: 'smooth' });
    closeTOC();
  }

  function updateActiveTOCEntry() {
    if (tocHeadings.length === 0) return;
    var activeIdx = 0;
    var threshold = 80;
    for (var i = 0; i < tocHeadings.length; i++) {
      var top = tocHeadings[i].getBoundingClientRect().top;
      if (top - threshold <= 0) {
        activeIdx = i;
      } else {
        break;
      }
    }
    for (var j = 0; j < tocLinks.length; j++) {
      tocLinks[j].classList.toggle('active', j === activeIdx);
    }
    var activeLink = tocLinks[activeIdx];
    if (activeLink && tocPanelEl.classList.contains('open')) {
      var panelRect = tocListEl.getBoundingClientRect();
      var linkRect = activeLink.getBoundingClientRect();
      if (linkRect.top < panelRect.top || linkRect.bottom > panelRect.bottom) {
        activeLink.scrollIntoView({ block: 'center' });
      }
    }
  }

  function openTOC() {
    tocPanelEl.classList.add('open');
    tocBackdropEl.classList.add('open');
    tocToggleEl.classList.add('active');
    updateActiveTOCEntry();
  }

  function closeTOC() {
    tocPanelEl.classList.remove('open');
    tocBackdropEl.classList.remove('open');
    tocToggleEl.classList.remove('active');
  }

  function toggleTOC() {
    if (tocPanelEl.classList.contains('open')) {
      closeTOC();
    } else {
      openTOC();
    }
  }

  tocToggleEl.addEventListener('click', toggleTOC);
  tocCloseEl.addEventListener('click', closeTOC);
  tocBackdropEl.addEventListener('click', closeTOC);
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Escape' && tocPanelEl.classList.contains('open')) {
      closeTOC();
    }
  });
  window.addEventListener('scroll', function() {
    if (tocScrollRaf) return;
    tocScrollRaf = requestAnimationFrame(function() {
      tocScrollRaf = null;
      updateActiveTOCEntry();
    });
  }, { passive: true });

  // ── Scroll sync: anchor interpolation ───────────────────────
  function scrollToLine(line) {
    if (line === currentScrollLine) return;
    currentScrollLine = line;

    var prevHighlight = contentEl.querySelector(".folio-cursor-line");
    if (prevHighlight) prevHighlight.classList.remove("folio-cursor-line");

    var allBlocks = contentEl.querySelectorAll("[data-source-line]");
    if (allBlocks.length === 0) return;

    var before = null;
    var after = null;
    for (var i = 0; i < allBlocks.length; i++) {
      var el = allBlocks[i];
      var l = parseInt(el.getAttribute("data-source-line"), 10);
      if (isNaN(l)) continue;
      if (l <= line) {
        if (!before || l >= before.l) {
          before = { el: el, l: l };
        }
      } else if (!after || l < after.l) {
        after = { el: el, l: l };
      }
    }

    if (!before) {
      before = {
        el: allBlocks[0],
        l: parseInt(allBlocks[0].getAttribute("data-source-line"), 10) || 1
      };
    }

    before.el.classList.add("folio-cursor-line");

    var beforeTop = before.el.getBoundingClientRect().top + window.pageYOffset;
    var targetTop = beforeTop;

    if (after && after.l > before.l && line > before.l) {
      var afterTop = after.el.getBoundingClientRect().top + window.pageYOffset;
      if (afterTop > beforeTop) {
        var ratio = (line - before.l) / (after.l - before.l);
        targetTop = beforeTop + ratio * (afterTop - beforeTop);
      }
    }

    var margin = window.innerHeight * 0.1;
    var scrollY = Math.max(0, targetTop - margin);
    window.scrollTo({ top: scrollY, behavior: 'instant' });
  }

  // ── Bootstrap ───────────────────────────────────────────────
  connect();
})();
