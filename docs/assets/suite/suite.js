/* JHL Quality Suite — shared behaviour for the four Pages sites.
 * Source of truth: jhl-labs/jam docs/assets/suite/suite.js (copied verbatim
 * into the companion repos). No dependencies, no network access.
 *
 *  - theme: system | light | dark, stored under one key so the choice follows
 *    the reader across jam, test-cli, security-cli and spec-cli (same origin).
 *  - copy buttons: <button data-copy-target="id"> copies that element's text.
 *  - suite bar: injected at the top of <body> when the page has none, so older
 *    sub-pages get the same cross-site navigation without markup changes.
 */
(function () {
  "use strict";

  var storageKey = "jhl-suite-theme";
  var legacyKeys = ["jam-theme", "tc-theme", "security-cli-theme", "test-cli-theme", "theme"];
  var choices = { light: true, dark: true, system: true };
  var root = document.documentElement;
  var media = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;

  var suite = [
    { id: "jam", name: "JAM", url: "https://jhl-labs.github.io/jam/", role: { ko: "정적 품질 점수", en: "static quality score" } },
    { id: "test-cli", name: "test-cli", url: "https://jhl-labs.github.io/test-cli/", role: { ko: "테스트·커버리지", en: "tests & coverage" } },
    { id: "security-cli", name: "security-cli", url: "https://jhl-labs.github.io/security-cli/", role: { ko: "보안 스캔", en: "security scans" } },
    { id: "spec-cli", name: "spec-cli", url: "https://jhl-labs.github.io/spec-cli/", role: { ko: "요구사항 검증", en: "requirements" } }
  ];

  function readTheme() {
    try {
      var stored = window.localStorage.getItem(storageKey);
      if (!stored) {
        for (var i = 0; i < legacyKeys.length && !stored; i++) {
          stored = window.localStorage.getItem(legacyKeys[i]);
        }
      }
      return choices[stored] ? stored : "system";
    } catch (error) {
      return "system";
    }
  }

  function effectiveTheme(theme) {
    if (theme === "dark" || theme === "light") {
      return theme;
    }
    return media && media.matches ? "dark" : "light";
  }

  function applyTheme(theme) {
    if (!choices[theme]) {
      theme = "system";
    }
    root.setAttribute("data-theme", theme);
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      meta.setAttribute("content", effectiveTheme(theme) === "dark" ? "#0e131b" : "#f7f8fa");
    }
    document.querySelectorAll("[data-theme-choice]").forEach(function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-theme-choice") === theme ? "true" : "false");
    });
  }

  function saveTheme(theme) {
    try {
      if (theme === "system") {
        window.localStorage.removeItem(storageKey);
        legacyKeys.forEach(function (key) { window.localStorage.removeItem(key); });
      } else {
        window.localStorage.setItem(storageKey, theme);
      }
    } catch (error) {
      return;
    }
  }

  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var area = document.createElement("textarea");
      area.value = text;
      area.setAttribute("readonly", "");
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      try {
        document.execCommand("copy") ? resolve() : reject(new Error("copy failed"));
      } catch (error) {
        reject(error);
      } finally {
        document.body.removeChild(area);
      }
    });
  }

  function bindCopyButtons() {
    document.querySelectorAll("[data-copy-target]").forEach(function (button) {
      button.addEventListener("click", function () {
        var target = document.getElementById(button.getAttribute("data-copy-target"));
        if (!target) {
          return;
        }
        var idle = button.getAttribute("data-copy-label") || button.textContent;
        var done = button.getAttribute("data-copied-label") || idle;
        copyText(target.textContent.trim()).then(function () {
          button.textContent = done;
          window.setTimeout(function () { button.textContent = idle; }, 1600);
        }, function () {
          button.textContent = idle;
        });
      });
    });
  }

  function injectSuiteBar() {
    if (document.querySelector(".suite-bar")) {
      return;
    }
    var product = root.getAttribute("data-product") || "";
    var lang = (root.getAttribute("lang") || "ko").slice(0, 2) === "en" ? "en" : "ko";
    var bar = document.createElement("div");
    bar.className = "suite-bar";
    var nav = document.createElement("nav");
    nav.className = "suite-bar-inner";
    nav.setAttribute("aria-label", "JHL Quality Suite");
    var label = document.createElement("span");
    label.className = "suite-bar-label";
    label.textContent = "JHL Quality Suite";
    nav.appendChild(label);
    suite.forEach(function (item) {
      var link = document.createElement("a");
      link.href = item.url + (lang === "en" && item.id !== "spec-cli" && item.id !== "test-cli" ? "en/" : "");
      link.setAttribute("data-suite", item.id);
      if (item.id === product) {
        link.setAttribute("aria-current", "true");
      }
      link.appendChild(document.createTextNode(item.name));
      var role = document.createElement("span");
      role.className = "suite-bar-role";
      role.textContent = item.role[lang];
      link.appendChild(role);
      nav.appendChild(link);
    });
    bar.appendChild(nav);
    var skip = document.querySelector(".skip-link");
    if (skip && skip.parentNode === document.body) {
      document.body.insertBefore(bar, skip.nextSibling);
    } else {
      document.body.insertBefore(bar, document.body.firstChild);
    }
  }

  applyTheme(readTheme());

  function ready() {
    injectSuiteBar();
    applyTheme(readTheme());
    document.querySelectorAll("[data-theme-choice]").forEach(function (button) {
      button.addEventListener("click", function () {
        var theme = button.getAttribute("data-theme-choice");
        saveTheme(theme);
        applyTheme(theme);
      });
    });
    bindCopyButtons();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", ready);
  } else {
    ready();
  }

  if (media && media.addEventListener) {
    media.addEventListener("change", function () { applyTheme(readTheme()); });
  }
})();
