// TYSON//OS entry: the store feeds the shell, the hash router picks the page.
import { createStore } from "./store.js";
import { watch } from "./router.js";
import { createShell } from "./shell.js";
import { introSplash } from "./intro.js";
import { loadPrefs, applyPrefs } from "./settings.js";

// Preferences land on <html> before the shell builds anything, so the first paint is already themed.
applyPrefs(document, loadPrefs(localStorage), window.matchMedia.bind(window));
const store = createStore();
const shell = createShell({ doc: document, store });
watch(window, (route) => shell.show(route));
introSplash({ doc: document, win: window, store, session: window.sessionStorage });
store.start();
