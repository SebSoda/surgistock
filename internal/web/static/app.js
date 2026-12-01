// Mejoras progresivas: la aplicación funciona sin JavaScript.
(function () {
  "use strict";

  // Tema claro/oscuro persistente.
  var themeButton = document.getElementById("theme-toggle");
  if (themeButton) {
    themeButton.addEventListener("click", function () {
      var dark = document.documentElement.classList.toggle("dark");
      try { localStorage.setItem("surgistock_theme", dark ? "dark" : "light"); } catch (e) {}
    });
  }

  // Colapso del sidebar en escritorio.
  var sidebarButton = document.getElementById("sidebar-toggle");
  if (sidebarButton) {
    sidebarButton.addEventListener("click", function () {
      var collapsed = document.documentElement.classList.toggle("sidebar-collapsed");
      try { localStorage.setItem("surgistock_sidebar", collapsed ? "1" : "0"); } catch (e) {}
    });
  }

  // Vista simplificada: texto más grande, más contraste y controles amplios.
  var simpleButton = document.getElementById("simple-toggle");
  if (simpleButton) {
    var simpleLabel = simpleButton.querySelector(".simple-toggle-label");
    var syncSimple = function (enabled) {
      simpleButton.setAttribute("aria-pressed", enabled ? "true" : "false");
      simpleButton.title = enabled ? "Quitar vista simple" : "Activar vista simple";
      simpleButton.setAttribute("aria-label", simpleButton.title);
      if (simpleLabel) simpleLabel.textContent = enabled ? "Vista normal" : "Vista simple";
    };
    syncSimple(document.documentElement.classList.contains("simple-ui"));
    simpleButton.addEventListener("click", function () {
      var enabled = document.documentElement.classList.toggle("simple-ui");
      syncSimple(enabled);
      try { localStorage.setItem("surgistock_simple", enabled ? "1" : "0"); } catch (e) {}
    });
  }

  // Cerrar el menú móvil al navegar.
  var navToggle = document.getElementById("nav-toggle");
  if (navToggle) {
    var navLinks = document.querySelectorAll(".app-sidebar a");
    for (var n = 0; n < navLinks.length; n++) {
      navLinks[n].addEventListener("click", function () { navToggle.checked = false; });
    }
  }

  // Confirmaciones declarativas: data-confirm="mensaje" en el formulario.
  // Sin JavaScript el formulario se envía igual (degradación aceptable).
  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || !form.getAttribute) return;
    var message = form.getAttribute("data-confirm");
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  }, true);

  // Imprimir / guardar PDF con el diálogo del navegador.
  document.addEventListener("click", function (event) {
    var target = event.target;
    if (target && target.closest && target.closest("[data-print]")) {
      window.print();
    }
  });

  // Líneas de documento: añadir fila, autocompletar y avisar de stock.
  var docLines = document.querySelector("[data-doc-lines]");
  if (docLines) {
    var updateLineStock = function (row) {
      if (!row) return;
      var product = row.querySelector('select[name="product_id"]');
      var kind = row.querySelector('select[name="item_kind"]');
      var qty = row.querySelector('input[name="qty"]');
      var target = row.querySelector(".line-stock");
      var skuCell = row.querySelector(".line-sku");
      if (!product) return;
      var option = product.selectedOptions && product.selectedOptions[0];
      var isProduct = !kind || kind.value === "product";
      if (!isProduct || !product.value || !option) {
        if (skuCell) skuCell.textContent = "—";
        if (!target) return;
        target.textContent = "";
        target.className = "line-stock";
        return;
      }
      if (skuCell) skuCell.textContent = option.getAttribute("data-sku") || "—";
      if (!target) return;
      var stock = parseInt(option.getAttribute("data-stock") || "0", 10);
      var requested = parseInt((qty && qty.value) || "0", 10);
      if (requested > stock) {
        target.textContent = "Solo " + stock + " disponible(s). Marca «Bajo pedido» o guarda como borrador.";
        target.className = "line-stock warn";
      } else {
        target.textContent = stock + " disponible(s)";
        target.className = "line-stock";
      }
    };

    var addLineButton = document.querySelector("[data-add-line]");
    if (addLineButton) {
      addLineButton.addEventListener("click", function () {
        var body = docLines.querySelector("tbody");
        if (!body || !body.rows.length) return;
        var row = body.rows[body.rows.length - 1].cloneNode(true);
        row.querySelectorAll("input").forEach(function (input) {
          input.value = input.type === "number" ? "1" : "";
        });
        row.querySelectorAll("select").forEach(function (select) { select.selectedIndex = 0; });
        var stock = row.querySelector(".line-stock");
        if (stock) { stock.textContent = ""; stock.className = "line-stock"; }
        var skuCell = row.querySelector(".line-sku");
        if (skuCell) skuCell.textContent = "—";
        body.appendChild(row);
        updateLineStock(row);
        var first = row.querySelector("select, input");
        if (first) first.focus();
      });
    }

    docLines.addEventListener("change", function (event) {
      var target = event.target;
      if (!target || !target.name) return;
      var row = target.closest("tr");
      if (!row) return;
      if (target.name === "product_id") {
        var option = target.selectedOptions && target.selectedOptions[0];
        if (!option || !target.value) return;
        var kind = row.querySelector('select[name="item_kind"]');
        if (kind) kind.value = "product";
        var description = row.querySelector('input[name="description"]');
        var price = row.querySelector('input[name="price"]');
        if (description && !description.value) description.value = option.getAttribute("data-desc") || "";
        if (price && !price.value) price.value = option.getAttribute("data-price") || "";
      }
      if (target.name === "item_kind" && target.value !== "product") {
        var product = row.querySelector('select[name="product_id"]');
        if (product) product.selectedIndex = 0;
      }
      updateLineStock(row);
    });

    docLines.querySelectorAll("tbody tr").forEach(updateLineStock);
  }

  // Cerrar avisos flash.
  document.addEventListener("click", function (event) {
    var target = event.target;
    if (target && target.classList && target.classList.contains("flash-close")) {
      var flash = target.closest(".flash");
      if (flash) flash.remove();
    }
  });

  // Progreso en vivo de una importación de recibo (barra + intentos de modelo).
  var progressPanel = document.querySelector("[data-import-progress]");
  if (progressPanel) {
    var statusURL = progressPanel.getAttribute("data-status-url");
    var fill = progressPanel.querySelector(".progress-fill");
    var bar = progressPanel.querySelector(".progress");
    var label = progressPanel.querySelector("[data-progress-label]");
    var detail = progressPanel.querySelector("[data-progress-detail]");
    var attemptsEl = progressPanel.querySelector("[data-progress-attempts]");

    var renderAttempts = function (attempts) {
      if (!attemptsEl) return;
      while (attemptsEl.firstChild) attemptsEl.removeChild(attemptsEl.firstChild);
      (attempts || []).forEach(function (a) {
        var li = document.createElement("li");
        li.className = a.outcome === "ok" ? "succeeded" : "failed";
        var text = a.model;
        if (a.outcome === "ok") {
          text += " · OK";
        } else {
          text += " · error";
          if (a.code) text += " " + a.code;
          if (a.status) text += " " + a.status;
          if (a.message) text += " · " + a.message;
        }
        li.textContent = text;
        attemptsEl.appendChild(li);
      });
    };

    var poll = function () {
      fetch(statusURL, { headers: { Accept: "application/json" }, cache: "no-store" })
        .then(function (response) {
          if (!response.ok) throw new Error("HTTP " + response.status);
          return response.json();
        })
        .then(function (data) {
          var pct = Math.max(0, Math.min(100, data.progress || 0));
          if (fill) fill.style.width = pct + "%";
          if (bar) bar.setAttribute("aria-valuenow", String(pct));
          if (label) label.textContent = pct + "%";
          if (detail) {
            var text = "";
            if (data.stage === "queued") {
              text = "Solicitud en cola para enviarse a Gemini…";
            } else if (data.stage === "requesting") {
              text = "Petición enviada a Gemini · probando " + (data.active_model || "…") + "…";
            } else if (data.stage === "retrying") {
              text = "Reintentando con otro modelo" +
                (data.active_model ? " (" + data.active_model + ")" : "") + "…";
            } else if (data.stage === "parsing") {
              text = "Respuesta recibida · depurando productos…";
            }
            detail.textContent = text;
          }
          renderAttempts(data.attempts);
          if (data.done) {
            window.setTimeout(function () { window.location.reload(); }, 400);
            return;
          }
          window.setTimeout(poll, 1500);
        })
        .catch(function () {
          window.setTimeout(poll, 2500);
        });
    };
    poll();
  }

  // ---- Revisión editable de la factura ----
  // Contador y "seleccionar todo" de los productos marcados para categorizar.
  var pickCount = function () {
    var picked = document.querySelectorAll("[data-pick]:checked").length;
    var labels = document.querySelectorAll("[data-pick-count]");
    for (var i = 0; i < labels.length; i++) labels[i].textContent = String(picked);
    updateBulkState(picked);
    return picked;
  };

  var updateBulkState = function (picked) {
    var btn = document.querySelector('button[value="assign"]');
    if (btn) {
      btn.setAttribute("aria-disabled", picked === 0 ? "true" : "false");
      btn.classList.toggle("is-muted", picked === 0);
    }
  };

  var syncLinkBox = function (box) {
    if (!box) return;
    var checked = box.querySelector('[data-link-mode]:checked');
    var mode = checked ? checked.value : "new";
    var existing = box.querySelector("[data-link-existing]");
    var fresh = box.querySelector("[data-link-new]");
    if (existing) existing.classList.toggle("is-hidden", mode !== "existing");
    if (fresh) fresh.classList.toggle("is-hidden", mode !== "new");
    var details = box.closest("details");
    if (details) {
      var summary = details.querySelector("summary");
      if (summary) summary.textContent = mode === "existing" ? "vínculo" : "crear";
    }
  };

  var syncAllLinkBoxes = function () {
    var boxes = document.querySelectorAll("[data-link-box]");
    for (var i = 0; i < boxes.length; i++) syncLinkBox(boxes[i]);
  };

  document.addEventListener("change", function (event) {
    var target = event.target;
    if (!target || !target.matches) return;
    if (target.matches("[data-pick]")) pickCount();
    if (target.matches("[data-link-mode]")) syncLinkBox(target.closest("[data-link-box]"));
  });

  document.addEventListener("click", function (event) {
    var btn = event.target.closest ? event.target.closest("[data-pick-all]") : null;
    if (!btn) return;
    var section = btn.closest("[data-box]") || btn.closest(".review-section") || document;
    var boxes = section.querySelectorAll("[data-pick]");
    var allChecked = true;
    for (var i = 0; i < boxes.length; i++) {
      if (!boxes[i].checked) { allChecked = false; break; }
    }
    for (var j = 0; j < boxes.length; j++) boxes[j].checked = !allChecked;
    pickCount();
  });

  if (document.querySelector("[data-receipt-review]")) {
    syncAllLinkBoxes();
    pickCount();
  }

  // Marcar el filtro como enviado para evitar dobles clics.
  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || form.tagName !== "FORM") return;
    var button = form.querySelector('button[type="submit"]');
    if (button) {
      window.setTimeout(function () { button.disabled = true; }, 0);
      window.setTimeout(function () { button.disabled = false; }, 4000);
    }
  });
})();
