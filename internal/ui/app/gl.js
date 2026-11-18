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
