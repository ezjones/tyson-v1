// TYSON//OS entry: the store feeds the shell, the hash router picks the page.
import { createStore } from "./store.js";
import { watch } from "./router.js";
import { createShell } from "./shell.js";

const store = createStore();
const shell = createShell({ doc: document, store });
watch(window, (route) => shell.show(route));
store.start();
