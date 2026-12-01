// Aplica el tema y el estado del sidebar antes del primer pintado.
// Es un archivo externo para que la CSP pueda prohibir scripts inline.
(function () {
  "use strict";
  try {
    document.documentElement.classList.add("js");
    if (localStorage.getItem("surgistock_theme") === "dark") {
      document.documentElement.classList.add("dark");
    }
    if (localStorage.getItem("surgistock_sidebar") === "1") {
      document.documentElement.classList.add("sidebar-collapsed");
    }
    if (localStorage.getItem("surgistock_simple") === "1") {
      document.documentElement.classList.add("simple-ui");
    }
  } catch (e) {
    /* modo privado o almacenamiento bloqueado: se usa el tema por defecto */
  }
})();
