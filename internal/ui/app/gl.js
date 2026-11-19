// The two renderer settings that made three r128 draw the way the prototype was designed:
// no colour management, and a linear output colour space.
import * as THREE from "./vendor/three/three.module.min.js";

THREE.ColorManagement.enabled = false;

export function newRenderer(T, canvas) {
  const r = new T.WebGLRenderer({ canvas, antialias: true, alpha: true });
  r.setPixelRatio(Math.min(2, window.devicePixelRatio || 1));
  r.outputColorSpace = T.LinearSRGBColorSpace;
  return r;
}

// Every renderer the page makes is tracked by its canvas, so a screen can free the GPU contexts it made.
const tracked = new Map(); // canvas -> renderer

export function track(canvas, renderer) {
  tracked.set(canvas, renderer);
  return renderer;
}

/** Dispose and force-lose the context of every tracked canvas inside root (and only those). */
export function disposeIn(root) {
  let n = 0;
  for (const [canvas, r] of [...tracked]) {
    if (!root || !root.contains(canvas)) continue;
    tracked.delete(canvas);
    n++;
    try { r.dispose(); } catch (e) { /* already gone */ }
    try { r.forceContextLoss(); } catch (e) { /* already gone */ }
  }
  return n;
}

/** A scene's loop runs while its canvas is in the page and its renderer has not been freed. */
export function isLive(canvas) {
  return tracked.has(canvas);
}

export function liveCount() {
  return tracked.size;
}

if (typeof window !== "undefined") window.TYSON_GL_LIVE = liveCount;
