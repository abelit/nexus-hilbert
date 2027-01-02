(function () {
  "use strict";

  var NO_NOTES = "本页无备注 / No notes for this slide";
  var SWIPE_THRESHOLD = 40;
  var THEME_MODES = ["system", "light", "dark"];
  var THEME_LABELS = {
    system: { zh: "跟随系统", en: "System" },
    light: { zh: "浅色", en: "Light" },
    dark: { zh: "深色", en: "Dark" }
  };

  function init() {
    var stage = document.querySelector(".deck-stage");
    if (!stage) {
      return;
    }

    var slides = Array.prototype.slice.call(stage.querySelectorAll(".slide"));
    var total = slides.length;
    if (!total) {
      return;
    }

    var counter = document.querySelector(".deck-counter");
    var progress = document.querySelector(".deck-progress");
    var overview = document.querySelector("[data-deck-overview]");
    var notes = document.querySelector("[data-deck-notes]");
    var notesBody = document.querySelector("[data-deck-notes-body]");
    var overviewItems = overview
      ? Array.prototype.slice.call(overview.querySelectorAll("[data-deck-goto]"))
      : [];
    var current = 0;
    var touchStart = null;
    var root = document.documentElement;
    var colorMedia = typeof window.matchMedia === "function"
      ? window.matchMedia("(prefers-color-scheme: dark)")
      : null;
    var themeMode = normalizeThemeMode(root.getAttribute("data-theme-mode"));

    function normalizeThemeMode(mode) {
      return mode === "light" || mode === "dark" || mode === "system" ? mode : "system";
    }

    function resolveTheme(mode) {
      if (mode === "light" || mode === "dark") {
        return mode;
      }
      return colorMedia && colorMedia.matches ? "dark" : "light";
    }

    function clamp(index) {
      if (index < 0) {
        return 0;
      }
      if (index > total - 1) {
        return total - 1;
      }
      return index;
    }

    function indexFromHash() {
      var match = /^#(\d+)$/.exec(window.location.hash || "");
      if (!match) {
        return null;
      }
      var n = parseInt(match[1], 10);
      if (!(n >= 1 && n <= total)) {
        return null;
      }
      return n - 1;
    }

    function notesFor(index) {
      var raw = slides[index].getAttribute("data-notes");
      if (raw === null || !raw.trim()) {
        return NO_NOTES;
      }
      return raw;
    }

    function syncToggle(action, open) {
      var button = document.querySelector('[data-deck-action="' + action + '"]');
      if (button) {
        button.setAttribute("aria-pressed", open ? "true" : "false");
      }
    }

    function updateOverviewCurrent() {
      for (var i = 0; i < overviewItems.length; i++) {
        var item = overviewItems[i];
        if (parseInt(item.getAttribute("data-deck-goto"), 10) === current + 1) {
          item.setAttribute("aria-current", "true");
        } else {
          item.removeAttribute("aria-current");
        }
      }
    }

    function updateChrome() {
      if (counter) {
        counter.textContent = (current + 1) + " / " + total;
      }
      if (progress) {
        progress.max = total;
        progress.value = current + 1;
        progress.setAttribute("aria-valuetext", (current + 1) + " / " + total);
      }
      if (notesBody) {
        notesBody.textContent = notesFor(current);
      }
      updateOverviewCurrent();
    }

    function fitSlide(slide) {
      var layout = slide.querySelector(".slide-layout");
      if (!layout) {
        return;
      }
      layout.style.transform = "";
      layout.style.height = "";
      slide.removeAttribute("data-fitted");
      var availW = layout.clientWidth;
      var availH = layout.clientHeight;
      if (availW <= 0 || availH <= 0) {
        return;
      }
      // Measure the natural content box: height:auto collapses flex fill so
      // centered layouts report their real overflow instead of clipping it.
      layout.style.height = "auto";
      var needW = layout.scrollWidth;
      var needH = layout.scrollHeight;
      layout.style.height = "";
      if (needW <= 0 || needH <= 0) {
        return;
      }
      var scale = 1;
      if (needH > availH + 0.5) {
        scale = Math.min(scale, availH / needH);
      }
      if (needW > availW + 0.5) {
        scale = Math.min(scale, availW / needW);
      }
      if (scale < 0.999) {
        // Keep a small margin so print pagination cannot shave off a line.
        scale = Math.max(scale * 0.98, 0.1);
        layout.style.transform = "scale(" + scale.toFixed(4) + ")";
        slide.setAttribute("data-fitted", "true");
      }
    }

    function fitSlides() {
      if (!total) {
        return;
      }
      var root = document.documentElement;
      root.classList.add("deck-measuring");
      for (var i = 0; i < total; i++) {
        fitSlide(slides[i]);
      }
      root.classList.remove("deck-measuring");
    }

    var fitQueued = false;
    function scheduleFit() {
      if (fitQueued) {
        return;
      }
      fitQueued = true;
      window.requestAnimationFrame(function () {
        fitQueued = false;
        fitSlides();
      });
    }

    function applyTheme(mode) {
      themeMode = normalizeThemeMode(mode);
      var resolved = resolveTheme(themeMode);
      root.setAttribute("data-theme-mode", themeMode);
      root.setAttribute("data-theme", resolved);
      var button = document.querySelector('[data-deck-action="theme"]');
      if (button) {
        var label = THEME_LABELS[themeMode];
        button.setAttribute("aria-label", "主题：" + label.zh + " / Theme: " + label.en);
        button.setAttribute("title", "主题：" + label.zh + " / Theme: " + label.en + " (T)");
        button.setAttribute("data-theme-mode", themeMode);
      }
      scheduleFit();
    }

    function cycleTheme() {
      var index = THEME_MODES.indexOf(themeMode);
      if (index < 0) {
        index = 0;
      }
      return THEME_MODES[(index + 1) % THEME_MODES.length];
    }

    function writeHash() {
      var target = "#" + (current + 1);
      if (window.location.hash === target) {
        return;
      }
      try {
        window.history.replaceState(null, "", target);
      } catch (err) {
        // Best effort: replaceState may be blocked on file:// or sandboxed pages.
      }
    }

    function show(index, options) {
      var next = clamp(index);
      for (var i = 0; i < total; i++) {
        if (i === next) {
          slides[i].setAttribute("data-active", "");
        } else {
          slides[i].removeAttribute("data-active");
        }
      }
      current = next;
      updateChrome();
      if (!options || options.hash !== false) {
        writeHash();
      }
    }

    function step(delta) {
      show(current + delta);
    }

    function toggleOverview(force) {
      if (!overview) {
        return;
      }
      var isOpen = !overview.hasAttribute("hidden");
      var open = typeof force === "boolean" ? force : !isOpen;
      if (open === isOpen) {
        return;
      }
      if (open) {
        overview.removeAttribute("hidden");
        var activeItem = null;
        for (var i = 0; i < overviewItems.length; i++) {
          if (parseInt(overviewItems[i].getAttribute("data-deck-goto"), 10) === current + 1) {
            activeItem = overviewItems[i];
            break;
          }
        }
        if (!activeItem) {
          activeItem = overviewItems[0];
        }
        if (activeItem && typeof activeItem.focus === "function") {
          activeItem.focus();
        }
      } else {
        overview.setAttribute("hidden", "");
        var overviewButton = document.querySelector('[data-deck-action="overview"]');
        if (overviewButton && typeof overviewButton.focus === "function") {
          overviewButton.focus();
        }
      }
      syncToggle("overview", open);
    }

    function toggleNotes(force) {
      if (!notes) {
        return;
      }
      var isOpen = !notes.hasAttribute("hidden");
      var open = typeof force === "boolean" ? force : !isOpen;
      if (open === isOpen) {
        return;
      }
      if (open) {
        if (notesBody) {
          notesBody.textContent = notesFor(current);
        }
        notes.removeAttribute("hidden");
      } else {
        var focusWasInside = notes.contains(document.activeElement);
        notes.setAttribute("hidden", "");
        if (focusWasInside) {
          var notesButton = document.querySelector('[data-deck-action="notes"]');
          if (notesButton && typeof notesButton.focus === "function") {
            notesButton.focus();
          }
        }
      }
      syncToggle("notes", open);
    }

    function closeOverlays() {
      toggleOverview(false);
      toggleNotes(false);
    }

    function requestFullscreen() {
      var root = document.documentElement;
      try {
        if (document.fullscreenElement) {
          var exitResult = document.exitFullscreen();
          if (exitResult && typeof exitResult.catch === "function") {
            exitResult.catch(function () {});
          }
          return;
        }
        if (root && typeof root.requestFullscreen === "function") {
          var result = root.requestFullscreen();
          if (result && typeof result.catch === "function") {
            result.catch(function () {});
          }
        }
      } catch (err) {
        // Fullscreen may be unavailable or blocked by an embedding viewer.
      }
    }

    function isEditable(target) {
      if (!target || !target.tagName) {
        return false;
      }
      var tag = target.tagName.toLowerCase();
      return tag === "input" || tag === "textarea" || tag === "select" || target.isContentEditable === true;
    }

    function isInteractive(target) {
      if (!target) {
        return false;
      }
      if (target.isContentEditable === true) {
        return true;
      }
      if (typeof target.closest !== "function") {
        return false;
      }
      return !!target.closest(
        'button, a, input, textarea, select, summary, [role="button"], [role="link"], [contenteditable]:not([contenteditable="false"])'
      );
    }

    function onKeydown(event) {
      if (event.defaultPrevented || event.altKey) {
        return;
      }
      if (event.ctrlKey || event.metaKey) {
        if (event.key === "p" || event.key === "P" || event.code === "KeyP") {
          event.preventDefault();
          window.print();
        }
        return;
      }
      if (isEditable(event.target)) {
        return;
      }
      var key = event.key;
      var code = event.code || "";
      var isNavigationKey =
        key === "ArrowRight" || key === "ArrowLeft" || key === "PageDown" || key === "PageUp" ||
        key === " " || key === "Spacebar" || code === "Space" || key === "Home" || key === "End";
      // Focused controls own Space/Enter and navigation keys: let buttons
      // activate through their native click instead of advancing slides.
      if (isNavigationKey && isInteractive(event.target)) {
        return;
      }
      if (key === "ArrowRight" || key === "PageDown") {
        event.preventDefault();
        step(1);
      } else if (key === "ArrowLeft" || key === "PageUp") {
        event.preventDefault();
        step(-1);
      } else if (key === " " || key === "Spacebar" || code === "Space") {
        event.preventDefault();
        step(event.shiftKey ? -1 : 1);
      } else if (key === "Home") {
        event.preventDefault();
        show(0);
      } else if (key === "End") {
        event.preventDefault();
        show(total - 1);
      } else if (key === "Escape") {
        closeOverlays();
      } else if (code === "KeyF") {
        event.preventDefault();
        requestFullscreen();
      } else if (code === "KeyO") {
        event.preventDefault();
        toggleOverview();
      } else if (code === "KeyN") {
        event.preventDefault();
        toggleNotes();
      } else if (code === "KeyT") {
        event.preventDefault();
        applyTheme(cycleTheme());
      }
    }

    function onClick(event) {
      var target = event.target;
      if (!target || typeof target.closest !== "function") {
        return;
      }
      var gotoButton = target.closest("[data-deck-goto]");
      if (gotoButton) {
        var n = parseInt(gotoButton.getAttribute("data-deck-goto"), 10);
        if (n >= 1 && n <= total) {
          show(n - 1);
          toggleOverview(false);
        }
        return;
      }
      if (target.closest("[data-deck-close]")) {
        closeOverlays();
        return;
      }
      var actionButton = target.closest("[data-deck-action]");
      if (!actionButton) {
        return;
      }
      switch (actionButton.getAttribute("data-deck-action")) {
        case "prev":
          step(-1);
          break;
        case "next":
          step(1);
          break;
        case "overview":
          toggleOverview();
          break;
        case "notes":
          toggleNotes();
          break;
        case "theme":
          applyTheme(cycleTheme());
          break;
        case "fullscreen":
          requestFullscreen();
          break;
        case "print":
          window.print();
          break;
        default:
          break;
      }
    }

    function onTouchStart(event) {
      if (!event.touches || event.touches.length !== 1) {
        touchStart = null;
        return;
      }
      var t = event.touches[0];
      touchStart = { x: t.clientX, y: t.clientY };
    }

    function onTouchEnd(event) {
      if (!touchStart) {
        return;
      }
      var start = touchStart;
      touchStart = null;
      if (!event.changedTouches || !event.changedTouches.length) {
        return;
      }
      var t = event.changedTouches[0];
      var dx = t.clientX - start.x;
      var dy = t.clientY - start.y;
      if (Math.abs(dx) < SWIPE_THRESHOLD || Math.abs(dx) < Math.abs(dy)) {
        return;
      }
      step(dx < 0 ? 1 : -1);
    }

    function onTouchCancel() {
      touchStart = null;
    }

    function onHashChange() {
      var index = indexFromHash();
      if (index !== null && index !== current) {
        show(index, { hash: false });
      }
    }

    document.addEventListener("keydown", onKeydown);
    document.addEventListener("click", onClick);
    stage.addEventListener("touchstart", onTouchStart, { passive: true });
    stage.addEventListener("touchend", onTouchEnd, { passive: true });
    stage.addEventListener("touchcancel", onTouchCancel, { passive: true });
    window.addEventListener("hashchange", onHashChange);
    window.addEventListener("resize", scheduleFit);
    window.addEventListener("beforeprint", fitSlides);
    window.addEventListener("afterprint", scheduleFit);
    if (typeof window.ResizeObserver === "function") {
      new window.ResizeObserver(scheduleFit).observe(stage);
    }
    if (overview) {
      overview.addEventListener("click", function (event) {
        if (event.target === overview) {
          toggleOverview(false);
        }
      });
    }

    if (colorMedia) {
      var onSchemeChange = function () {
        if (themeMode === "system") {
          applyTheme("system");
        }
      };
      if (typeof colorMedia.addEventListener === "function") {
        colorMedia.addEventListener("change", onSchemeChange);
      } else if (typeof colorMedia.addListener === "function") {
        colorMedia.addListener(onSchemeChange);
      }
    }

    applyTheme(themeMode);
    var initial = indexFromHash();
    show(initial === null ? 0 : initial);
    fitSlides();
    document.documentElement.setAttribute("data-deck-ready", "true");
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init, { once: true });
  } else {
    init();
  }
})();
