const BAND_MEDIUM = 600;
const BAND_EXPANDED = 900;
const BAND_WIDE = 1280;
const KEYBOARD_THRESHOLD = 96;
function resolveClass(widthCSS) {
  if (widthCSS < BAND_MEDIUM) return "compact";
  if (widthCSS < BAND_EXPANDED) return "medium";
  if (widthCSS < BAND_WIDE) return "expanded";
  return "wide";
}
class ScreenWatch {
  constructor(options = {}) {
    this.sections = null;
    this.frame = 0;
    this.last = null;
    this.doc = options.doc ?? document;
    this.win = options.win ?? window;
    this.mql = options.mql ?? ((query) => this.win.matchMedia(query));
    this.root = options.root ?? this.doc.documentElement;
    this.publish();
    this.observeSections();
    this.win.addEventListener("resize", () => this.schedule(), { passive: true });
    this.win.addEventListener("orientationchange", () => this.schedule(), { passive: true });
    const vv = this.win.visualViewport;
    if (vv) {
      vv.addEventListener("resize", () => this.schedule(), { passive: true });
      vv.addEventListener("scroll", () => this.schedule(), { passive: true });
    }
    for (const query of this.queries()) {
      const mq = this.mql(query);
      mq.addEventListener?.("change", () => this.schedule());
    }
    this.doc.addEventListener("sheytan:view", () => this.schedule());
  }
  /** The preference/pointer media queries the system reads. */
  queries() {
    return [
      "(pointer: coarse)",
      "(hover: none)",
      "(prefers-reduced-motion: reduce)",
      "(prefers-contrast: more)",
      "(prefers-color-scheme: light)"
    ];
  }
  /** Read the live environment into a typed state (no guessing). */
  read() {
    const width = this.win.innerWidth;
    const height = this.win.innerHeight;
    const vv = this.win.visualViewport;
    let keyboardGap = 0;
    if (vv) keyboardGap = Math.max(0, height - (vv.height + vv.offsetTop));
    const dprRaw = this.win.devicePixelRatio;
    const dpr = Number.isFinite(dprRaw) && dprRaw > 0 ? Math.round(dprRaw * 100) / 100 : 1;
    return {
      screen: resolveClass(width),
      orientation: width >= height ? "landscape" : "portrait",
      pointer: this.mql("(pointer: coarse)").matches ? "coarse" : "fine",
      hover: this.mql("(hover: none)").matches ? "none" : "hover",
      motion: this.mql("(prefers-reduced-motion: reduce)").matches ? "reduce" : "full",
      contrast: this.mql("(prefers-contrast: more)").matches ? "more" : "normal",
      scheme: this.mql("(prefers-color-scheme: light)").matches ? "light" : "dark",
      keyboard: keyboardGap > KEYBOARD_THRESHOLD ? "open" : "closed",
      dpr,
      width,
      height
    };
  }
  /** Publish: attributes + custom properties + one shell event. */
  publish() {
    const st = this.read();
    const prev = this.last;
    this.last = st;
    const set = (name, value) => {
      if (this.root.dataset[name] !== value) this.root.dataset[name] = value;
    };
    set("screen", st.screen);
    set("orientation", st.orientation);
    set("pointer", st.pointer);
    set("hover", st.hover);
    set("motion", st.motion);
    set("contrast", st.contrast);
    set("scheme", st.scheme);
    set("keyboard", st.keyboard);
    set("dpr", st.dpr >= 2 ? "high" : "low");
    this.root.style.setProperty("--sheytan-vvh", st.height + "px");
    const vv = this.win.visualViewport;
    const gap = vv ? Math.max(0, st.height - (vv.height + vv.offsetTop)) : 0;
    this.root.style.setProperty("--sheytan-kb", gap + "px");
    for (const section of this.doc.querySelectorAll(".view")) {
      if (section.hidden) continue;
      const w = section.getBoundingClientRect().width;
      section.dataset.csize = resolveClass(Math.round(w));
    }
    if (!prev || this.changed(prev, st)) {
      this.doc.dispatchEvent(
        new CustomEvent("sheytan:screen", { detail: st })
      );
    }
  }
  changed(a, b) {
    return a.screen !== b.screen || a.orientation !== b.orientation || a.pointer !== b.pointer || a.hover !== b.hover || a.motion !== b.motion || a.contrast !== b.contrast || a.scheme !== b.scheme || a.keyboard !== b.keyboard || a.dpr !== b.dpr;
  }
  schedule() {
    if (this.frame) return;
    this.frame = this.win.requestAnimationFrame(() => {
      this.frame = 0;
      this.publish();
    });
  }
  /**
   * Per-section container observation: data-csize refreshes whenever a
   * VISIBLE section's box actually changes (split pane, rail collapse,
   * window resize, rotation). Hidden sections are skipped — an
   * unmounted tab has no box to read.
   */
  observeSections() {
    if (typeof ResizeObserver !== "function") return;
    const ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        const el = entry.target;
        if (el.hidden) continue;
        el.dataset.csize = resolveClass(Math.round(entry.contentRect.width));
      }
    });
    this.sections = ro;
    for (const section of this.doc.querySelectorAll(".view")) {
      ro.observe(section);
    }
    const mo = new MutationObserver(() => {
      for (const section of this.doc.querySelectorAll(".view")) {
        ro.observe(section);
      }
    });
    mo.observe(this.doc.body, { childList: true, subtree: false });
  }
  /** Release observers and listeners (used by shell tests/dispose). */
  dispose() {
    this.sections?.disconnect();
    if (this.frame) this.win.cancelAnimationFrame(this.frame);
    this.frame = 0;
  }
}
if (document.documentElement.dataset.screenWatch !== "on") {
  document.documentElement.dataset.screenWatch = "on";
  new ScreenWatch();
}
export {
  ScreenWatch,
  resolveClass
};
