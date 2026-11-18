import { html, mount } from "./html.js";
import { WebGLRenderer, Scene, PerspectiveCamera, BoxGeometry, EdgesGeometry, LineSegments, LineBasicMaterial } from "./vendor/three/three.module.min.js";

mount(document.getElementById("app"), html`<h1>TYSON//OS</h1><canvas id="wire" width="240" height="240"></canvas>`);

// One still wireframe: proves the module, the vendored three and the font load under the CSP.
const canvas = document.getElementById("wire");
try {
  const renderer = new WebGLRenderer({ canvas, alpha: true, antialias: true });
  const scene = new Scene();
  const camera = new PerspectiveCamera(40, 1, 0.1, 100);
  camera.position.set(3, 2.4, 4);
  camera.lookAt(0, 0, 0);
  const box = new LineSegments(new EdgesGeometry(new BoxGeometry(1.6, 1.6, 1.6)), new LineBasicMaterial({ color: 0x3fe0d0 }));
  scene.add(box);
  renderer.render(scene, camera);
} catch (e) {
  canvas.remove(); // no WebGL: the stub stays text only
}
