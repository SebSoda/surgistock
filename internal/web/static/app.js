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

  // Prefijo de cédula/RIF según el tipo de cliente.
  var customerKind = document.querySelector("[data-customer-kind]");
  var taxPrefix = document.querySelector("[data-tax-prefix]");
  var taxNumber = document.querySelector('input[name="tax_id_number"]');
  if (customerKind && taxPrefix) {
    customerKind.addEventListener("change", function () {
      taxPrefix.value = customerKind.value === "paciente" ? "V" : "J";
    });
  }
  if (taxNumber) {
    taxNumber.addEventListener("blur", function () {
      // Si pegan "V-30120382", el prefijo ya vive en su propio selector.
      this.value = this.value.trim().replace(/^[A-Za-z][\s.-]*/, "");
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

  // ---- Diálogos modales ----
  var restoreDialogFocus = function (dialog) {
    var target = dialog && dialog._returnFocus;
    if (target && typeof target.focus === "function" && document.contains(target)) {
      window.setTimeout(function () { target.focus(); }, 0);
    }
  };
  var openDialog = function (dialog, trigger) {
    if (!dialog) return;
    dialog._returnFocus = trigger || document.activeElement;
    if (typeof dialog.showModal === "function") {
      if (dialog.open) dialog.close();
      dialog.showModal();
    } else {
      dialog.setAttribute("open", "");
    }
    var first = dialog.querySelector("[autofocus]") ||
      dialog.querySelector("input:not([type=hidden]), select, textarea") ||
      dialog.querySelector("button");
    if (first && first.focus) {
      window.setTimeout(function () { try { first.focus(); } catch (e) {} }, 0);
    }
  };
  var closeDialog = function (dialog) {
    if (!dialog) return;
    if (typeof dialog.close === "function" && dialog.open) {
      dialog.close();
    } else {
      dialog.removeAttribute("open");
      restoreDialogFocus(dialog);
    }
  };

  var modalDialogs = document.querySelectorAll("dialog[data-dialog]");
  for (var d = 0; d < modalDialogs.length; d++) {
    var modalDialog = modalDialogs[d];
    if (modalDialog.hasAttribute("data-inline-fallback")) {
      modalDialog.removeAttribute("data-inline-fallback");
      modalDialog.removeAttribute("open");
    }
    modalDialog.addEventListener("close", function () { restoreDialogFocus(this); });
    modalDialog.addEventListener("click", function (event) {
      if (event.target === this && !this.hasAttribute("data-no-backdrop")) closeDialog(this);
    });
  }

  var autoDialog = document.querySelector("dialog[data-dialog-autopen]");
  if (autoDialog) {
    autoDialog.removeAttribute("data-dialog-autopen");
    window.setTimeout(function () { openDialog(autoDialog, null); }, 30);
  }

  document.addEventListener("click", function (event) {
    var target = event.target;
    if (!target || !target.closest) return;
    var categoryRename = target.closest("[data-category-rename]");
    if (categoryRename) {
      var renameDialog = document.getElementById("category-rename-modal");
      var renameForm = renameDialog ? renameDialog.querySelector("[data-category-rename-form]") : null;
      var renameInput = renameDialog ? renameDialog.querySelector("[data-category-rename-name]") : null;
      if (renameDialog && renameForm && renameInput) {
        event.preventDefault();
        renameForm.action = "/categorias/" + categoryRename.getAttribute("data-id") + "/renombrar";
        renameInput.value = categoryRename.getAttribute("data-name") || "";
        openDialog(renameDialog, categoryRename);
      }
      return;
    }
    var copyButton = target.closest("[data-copy-target]");
    if (copyButton) {
      var selector = copyButton.getAttribute("data-copy-target");
      var source = selector ? document.querySelector(selector) : null;
      if (source) {
        var text = source.value || source.textContent || "";
        var status = copyButton.parentElement ? copyButton.parentElement.querySelector("[data-copy-status]") : null;
        var done = function (ok) {
          if (status) status.textContent = ok ? "Prompt copiado." : "Selecciona el texto y cópialo manualmente.";
        };
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(function () { done(true); }, function () {
            source.focus();
            source.select();
            try { done(document.execCommand("copy")); } catch (e) { done(false); }
          });
        } else {
          source.focus();
          source.select();
          try { done(document.execCommand("copy")); } catch (e) { done(false); }
        }
        return;
      }
    }
    var opener = target.closest("[data-dialog-open]");
    if (opener) {
      var selector = opener.getAttribute("data-dialog-open");
      var dialog = selector ? document.querySelector(selector) : null;
      if (dialog) {
        event.preventDefault();
        openDialog(dialog, opener);
        return;
      }
    }
    var closer = target.closest("[data-dialog-close]");
    if (closer) {
      event.preventDefault();
      closeDialog(closer.closest("dialog"));
      return;
    }
    var rowHref = rowHrefFromEvent(event);
    if (rowHref) {
      event.preventDefault();
      window.location.assign(rowHref);
    }
  });

  // Confirmaciones declarativas con modal; sin JS el formulario se envía igual.
  var confirmDialog = document.getElementById("confirm-modal");
  var confirmMessage = confirmDialog ? confirmDialog.querySelector("[data-confirm-message]") : null;
  var confirmAccept = confirmDialog ? confirmDialog.querySelector("[data-confirm-accept]") : null;
  var pendingConfirmForm = null;

  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || !form.getAttribute) return;
    var message = form.getAttribute("data-confirm");
    if (!message) return;
    if (form.getAttribute("data-confirmed") === "1") {
      form.removeAttribute("data-confirmed");
      return;
    }
    if (!confirmDialog || typeof confirmDialog.showModal !== "function") {
      if (!window.confirm(message)) event.preventDefault();
      return;
    }
    event.preventDefault();
    pendingConfirmForm = form;
    if (confirmMessage) confirmMessage.textContent = message;
    var label = form.getAttribute("data-confirm-label");
    if (confirmAccept) {
      confirmAccept.textContent = label || "Confirmar";
      confirmAccept.className = "btn " + (/eliminar|anular|baja|borrar/i.test(message) ? "btn-danger" : "btn-primary");
    }
    openDialog(confirmDialog, form.querySelector('button[type="submit"]') || form);
  }, true);

  if (confirmAccept) {
    confirmAccept.addEventListener("click", function () {
      var form = pendingConfirmForm;
      pendingConfirmForm = null;
      closeDialog(confirmDialog);
      if (!form) return;
      form.setAttribute("data-confirmed", "1");
      if (form.requestSubmit) form.requestSubmit(); else form.submit();
    });
  }
  if (confirmDialog) {
    confirmDialog.addEventListener("close", function () { pendingConfirmForm = null; });
  }

  // Estado de carga dentro de modales mientras el formulario se envía.
  document.addEventListener("submit", function (event) {
    var form = event.target;
    if (!form || form.tagName !== "FORM" || event.defaultPrevented) return;
    if (!form.closest("dialog.modal")) return;
    var button = form.querySelector('button[type="submit"]');
    if (!button) return;
    button.setAttribute("aria-busy", "true");
    button.setAttribute("data-label", button.textContent);
    button.textContent = "Guardando…";
    window.setTimeout(function () { button.disabled = true; }, 0);
  });

  // Botón flotante de volver: usa el historial cuando existe.
  var backButton = document.querySelector("[data-back]");
  if (backButton) {
    backButton.addEventListener("click", function (event) {
      if (window.history.length > 1) {
        event.preventDefault();
        window.history.back();
      }
    });
  }

  // Filas navegables: toda la bandeja abre su ficha, salvo que el clic sea
  // sobre un control, formulario o enlace propio de la fila.
  var rowLinks = document.querySelectorAll("tr[data-row-href]");
  for (var r = 0; r < rowLinks.length; r++) {
    rowLinks[r].classList.add("row-link");
    if (!rowLinks[r].hasAttribute("tabindex")) {
      rowLinks[r].setAttribute("tabindex", "0");
    }
  }

  function rowHrefFromEvent(event) {
    var target = event.target;
    if (!target || !target.closest) return null;
    var row = target.closest("tr[data-row-href]");
    if (!row) return null;
    if (target.closest("a, button, input, select, textarea, label, form, summary, details")) return null;
    var selection = window.getSelection ? String(window.getSelection()) : "";
    if (selection.trim() !== "") return null;
    return row.getAttribute("data-row-href");
  }

  document.addEventListener("keydown", function (event) {
    if (event.key !== "Enter" && event.key !== " ") return;
    var target = event.target;
    if (!target || !target.matches || !target.matches("tr[data-row-href]")) return;
    var href = target.getAttribute("data-row-href");
    if (!href) return;
    event.preventDefault();
    window.location.assign(href);
  });

  // Imprimir / guardar PDF con el diálogo del navegador.
  document.addEventListener("click", function (event) {
    var target = event.target;
    if (target && target.closest && target.closest("[data-print]")) {
      window.print();
    }
  });

  // ---- Wizard de facturación y editor de líneas ----
  var wizard = document.querySelector("[data-wizard]");
  if (wizard) {
    var wizardForm = wizard.querySelector("[data-wizard-form]");
    var steps = Array.prototype.slice.call(wizard.querySelectorAll("[data-step]"));
    var tabs = Array.prototype.slice.call(wizard.querySelectorAll("[data-goto]"));
    var wizardStatus = wizard.querySelector("[data-wizard-status]");
    var docLines = wizardForm ? wizardForm.querySelector("[data-doc-lines]") : null;
    var tbody = docLines ? docLines.querySelector("tbody") : null;
    var lineList = wizard.querySelector("[data-line-list]");
    var lineEmpty = wizard.querySelector("[data-line-empty]");
    var reviewSummary = wizard.querySelector("[data-review-summary]");
    var reviewLines = wizard.querySelector("[data-review-lines]");
    var reviewWarning = wizard.querySelector("[data-review-warning]");
    var etaInput = wizardForm ? wizardForm.querySelector("[data-backorder-eta]") : null;
    var backorderNote = wizard.querySelector("[data-backorder-note]");
    var currentStep = parseInt(wizard.getAttribute("data-start-step") || "1", 10);
    if (!(currentStep >= 1 && currentStep <= steps.length)) currentStep = 1;
    var maxStep = currentStep;
    var editingRow = null;

    var lineDialog = document.getElementById("line-modal");
    var lineForm = lineDialog ? lineDialog.querySelector("[data-line-form]") : null;
    var lineTitle = lineDialog ? lineDialog.querySelector("[data-line-title]") : null;
    var lineError = lineDialog ? lineDialog.querySelector("[data-line-error]") : null;
    var lineProduct = lineDialog ? lineDialog.querySelector("[data-line-product]") : null;
    var lineCode = lineDialog ? lineDialog.querySelector("[data-line-code]") : null;
    var lineStock = lineDialog ? lineDialog.querySelector("[data-line-stock]") : null;
    var lineDescription = lineDialog ? lineDialog.querySelector("[data-line-description]") : null;
    var lineQty = lineDialog ? lineDialog.querySelector("[data-line-qty]") : null;
    var linePrice = lineDialog ? lineDialog.querySelector("[data-line-price]") : null;
    var lineDiscount = lineDialog ? lineDialog.querySelector("[data-line-discount]") : null;
    var lineTax = lineDialog ? lineDialog.querySelector("[data-line-tax]") : null;
    var lineFulfillment = lineDialog ? lineDialog.querySelector("[data-line-fulfillment]") : null;
    var lineEta = lineDialog ? lineDialog.querySelector("[data-line-eta]") : null;
    var lineEtaField = lineDialog ? lineDialog.querySelector("[data-line-eta-field]") : null;
    var lineTaxField = lineDialog ? lineDialog.querySelector("[data-line-tax-field]") : null;
    var lineFulfillmentField = lineDialog ? lineDialog.querySelector("[data-line-fulfillment-field]") : null;
    var lineProductFields = lineDialog ? lineDialog.querySelector("[data-line-product-fields]") : null;
    var lineStockHint = lineDialog ? lineDialog.querySelector("[data-line-stock-hint]") : null;
    var lineSave = lineDialog ? lineDialog.querySelector("[data-line-save]") : null;

    var makeEl = function (tag, className, text) {
      var el = document.createElement(tag);
      if (className) el.className = className;
      if (text !== undefined && text !== null) el.textContent = text;
      return el;
    };
    var fieldEl = function (row, name) { return row ? row.querySelector('[name="' + name + '"]') : null; };
    var fieldValue = function (row, name) {
      var el = fieldEl(row, name);
      return el ? el.value : "";
    };
    var setField = function (row, name, value) {
      var el = fieldEl(row, name);
      if (el) el.value = value;
    };
    var num = function (value) {
      var raw = String(value || "").trim().replace(/\s/g, "");
      if (!raw) return 0;
      if (raw.indexOf(",") !== -1) raw = raw.replace(/\./g, "").replace(",", ".");
      var n = parseFloat(raw);
      return isNaN(n) ? 0 : n;
    };
    var money = function (value) { return "$" + value.toFixed(2); };
    var rowKind = function (row) { return fieldValue(row, "item_kind") || "product"; };
    var rowProductOption = function (row) {
      var select = fieldEl(row, "product_id");
      return select && select.selectedIndex >= 0 ? select.options[select.selectedIndex] : null;
    };
    var rowProductID = function (row) { return fieldValue(row, "product_id"); };
    var rowTax = function (row) { return fieldValue(row, "tax_kind") || "gravado"; };
    var rowFulfillment = function (row) { return fieldValue(row, "fulfillment") || "stock"; };
    var rowPrice = function (row) {
      var raw = String(fieldValue(row, "price") || "").trim();
      if (raw) return num(raw);
      var option = rowProductOption(row);
      if (option && option.value) return num(option.getAttribute("data-price"));
      return 0;
    };
    var taxLabel = function (value) {
      if (value === "exento") return "Exento";
      if (value === "exonerado") return "Exonerado";
      return "Gravado";
    };
    var kindLabel = function (value) {
      if (value === "service") return "Servicio";
      if (value === "other") return "Otro";
      return "Producto";
    };
    var isEmptyRow = function (row) {
      if (!row) return true;
      var qty = String(fieldValue(row, "qty") || "1").trim() || "1";
      return !rowProductID(row) &&
        !String(fieldValue(row, "description") || "").trim() &&
        !String(fieldValue(row, "price") || "").trim() &&
        !String(fieldValue(row, "discount") || "").trim() &&
        qty === "1";
    };
    var resetRow = function (row) {
      if (!row) return;
      setField(row, "product_id", "");
      setField(row, "description", "");
      setField(row, "qty", "1");
      setField(row, "price", "");
      setField(row, "discount", "");
      setField(row, "item_kind", "product");
      setField(row, "tax_kind", "gravado");
      setField(row, "fulfillment", "stock");
      var sku = row.querySelector(".line-sku");
      if (sku) sku.textContent = "—";
      var stock = row.querySelector(".line-stock");
      if (stock) { stock.textContent = ""; stock.className = "line-stock"; }
    };
    var rows = function () {
      return tbody ? Array.prototype.slice.call(tbody.rows) : [];
    };
    var findEmptyRow = function () {
      var all = rows();
      for (var i = 0; i < all.length; i++) {
        if (isEmptyRow(all[i])) return all[i];
      }
      return null;
    };
    var ensureEmptyRow = function () {
      var row = findEmptyRow();
      if (row) return row;
      var last = tbody && tbody.rows.length ? tbody.rows[tbody.rows.length - 1] : null;
      if (!last) return null;
      row = last.cloneNode(true);
      resetRow(row);
      tbody.appendChild(row);
      return row;
    };
    var hasBackorders = function () {
      return rows().some(function (row) {
        return !isEmptyRow(row) && rowFulfillment(row) === "backorder";
      });
    };
    var documentTypeLabel = function () {
      var checked = wizardForm ? wizardForm.querySelector('input[name="doc_type"]:checked') : null;
      if (!checked) return "Sin definir";
      if (checked.value === "factura") return "Factura interna";
      if (checked.value === "nota_entrega") return "Nota de entrega";
      return "Cotización";
    };
    var customerLabel = function () {
      var select = wizardForm ? wizardForm.querySelector('select[name="customer_id"]') : null;
      if (!select || !select.selectedOptions || !select.selectedOptions[0]) return "Consumidor final";
      return select.selectedOptions[0].textContent || "Consumidor final";
    };

    var buildLineCard = function (row) {
      var option = rowProductOption(row);
      var kind = rowKind(row);
      var description = String(fieldValue(row, "description") || "").trim();
      var title = (option && option.value ? option.getAttribute("data-desc") : "") || description || kindLabel(kind);
      var code = (option && option.value ? option.getAttribute("data-sku") : "") || "—";
      var qty = parseInt(fieldValue(row, "qty"), 10) || 0;
      var price = rowPrice(row);
      var discount = num(fieldValue(row, "discount"));
      var total = Math.max(0, qty * price - discount);
      var stock = option ? parseInt(option.getAttribute("data-stock") || "0", 10) : 0;
      var insufficient = kind === "product" && option && option.value && qty > stock;
      var delivery = rowFulfillment(row) === "backorder" ? "Bajo pedido" : "Stock";

      var card = makeEl("article", "line-card" + (insufficient ? " warn" : ""));
      var main = makeEl("div", "line-card-main");
      var top = makeEl("div", "line-card-top");
      top.appendChild(makeEl("span", "sku", code));
      top.appendChild(makeEl("span", "line-card-title", title));
      if (kind !== "product") top.appendChild(makeEl("span", "tag", kindLabel(kind)));
      if (rowFulfillment(row) === "backorder") top.appendChild(makeEl("span", "tag tag-backorder", "bajo pedido"));
      if (insufficient) top.appendChild(makeEl("span", "tag warn-tag", "stock insuficiente"));
      main.appendChild(top);

      var meta = qty + " × " + money(price);
      if (discount > 0) meta += " − " + money(discount) + " de descuento";
      meta += " · " + taxLabel(rowTax(row)) + " · " + delivery;
      main.appendChild(makeEl("div", "line-card-meta", meta));

      var actions = makeEl("div", "line-card-actions");
      var edit = makeEl("button", "btn btn-soft btn-sm", "Editar");
      edit.type = "button";
      edit.addEventListener("click", function () { openLineModal(row, false, edit); });
      var remove = makeEl("button", "btn btn-ghost btn-sm danger-text", "Quitar");
      remove.type = "button";
      remove.addEventListener("click", function () {
        resetRow(row);
        renderLines();
        updateSummary();
      });
      actions.appendChild(edit);
      actions.appendChild(remove);

      card.appendChild(main);
      card.appendChild(makeEl("div", "line-card-total", money(total)));
      card.appendChild(actions);
      return card;
    };

    var renderLines = function () {
      if (!lineList) return;
      while (lineList.firstChild) lineList.removeChild(lineList.firstChild);
      var count = 0;
      rows().forEach(function (row) {
        if (isEmptyRow(row)) return;
        count++;
        lineList.appendChild(buildLineCard(row));
      });
      if (lineEmpty) lineEmpty.hidden = count > 0;
    };

    var showStepError = function (step, message) {
      steps.forEach(function (section, index) {
        var error = section.querySelector("[data-step-error]");
        if (error) error.textContent = index + 1 === step ? message : "";
      });
    };
    var clearStepError = function () { showStepError(0, ""); };

    var updateSummary = function () {
      var activeRows = rows().filter(function (row) { return !isEmptyRow(row); });
      var total = 0;
      activeRows.forEach(function (row) {
        var qty = parseInt(fieldValue(row, "qty"), 10) || 0;
        var price = rowPrice(row);
        var discount = num(fieldValue(row, "discount"));
        total += Math.max(0, qty * price - discount);
      });
      var backorder = hasBackorders();
      if (etaInput) {
        etaInput.required = backorder;
        if (backorder) etaInput.setAttribute("aria-required", "true");
        else etaInput.removeAttribute("aria-required");
      }
      if (backorderNote) backorderNote.hidden = !backorder;

      if (reviewSummary) {
        while (reviewSummary.firstChild) reviewSummary.removeChild(reviewSummary.firstChild);
        var summary = [
          ["Documento", documentTypeLabel()],
          ["Cliente", customerLabel()],
          ["Artículos", String(activeRows.length)],
          ["Total estimado", money(total)],
          ["Entrega bajo pedido", etaInput && etaInput.value ? etaInput.value : "—"]
        ];
        summary.forEach(function (item) {
          var box = makeEl("div", "review-item");
          box.appendChild(makeEl("span", "", item[0]));
          box.appendChild(makeEl("strong", "", item[1]));
          reviewSummary.appendChild(box);
        });
      }
      if (reviewLines) {
        while (reviewLines.firstChild) reviewLines.removeChild(reviewLines.firstChild);
        activeRows.forEach(function (row) {
          var option = rowProductOption(row);
          var kind = rowKind(row);
          var title = (option && option.value ? option.getAttribute("data-desc") : "") ||
            String(fieldValue(row, "description") || "").trim() || kindLabel(kind);
          var code = (option && option.value ? option.getAttribute("data-sku") : "") || "—";
          var qty = parseInt(fieldValue(row, "qty"), 10) || 0;
          var price = rowPrice(row);
          var discount = num(fieldValue(row, "discount"));
          var line = makeEl("div", "review-line");
          var info = makeEl("div", "");
          info.appendChild(makeEl("strong", "", code + " · " + title));
          info.appendChild(makeEl("small", "", qty + " × " + money(price) + (discount > 0 ? " − " + money(discount) : "") + " · " + kindLabel(kind)));
          line.appendChild(info);
          line.appendChild(makeEl("span", "review-line-total", money(Math.max(0, qty * price - discount))));
          reviewLines.appendChild(line);
        });
      }
      if (reviewWarning) {
        if (!activeRows.length) reviewWarning.textContent = "Agrega al menos un artículo antes de guardar.";
        else if (backorder && (!etaInput || !etaInput.value)) reviewWarning.textContent = "Indica la fecha estimada de entrega para las líneas bajo pedido.";
        else reviewWarning.textContent = "";
      }
    };

    var clearLineError = function () {
      if (!lineError) return;
      lineError.textContent = "";
      lineError.hidden = true;
    };
    var showLineError = function (message) {
      if (!lineError) return;
      lineError.textContent = message;
      lineError.hidden = false;
    };

    var selectedLineKind = function () {
      var checked = lineForm ? lineForm.querySelector('input[name="line_kind"]:checked') : null;
      return checked ? checked.value : "product";
    };

    var syncLineModal = function () {
      if (!lineForm) return;
      var kind = selectedLineKind();
      var isProduct = kind === "product";
      if (lineProductFields) lineProductFields.hidden = !isProduct;
      if (lineTaxField) lineTaxField.hidden = isProduct;
      if (lineFulfillmentField) lineFulfillmentField.hidden = !isProduct;
      if (lineEtaField) lineEtaField.hidden = !(isProduct && lineFulfillment && lineFulfillment.value === "backorder");
      if (!isProduct && lineFulfillment) lineFulfillment.value = "stock";

      var option = lineProduct && lineProduct.selectedIndex >= 0 ? lineProduct.options[lineProduct.selectedIndex] : null;
      if (lineCode) lineCode.textContent = option && option.value ? (option.getAttribute("data-sku") || "—") : "—";
      if (lineStock) {
        if (option && option.value) {
          var stock = parseInt(option.getAttribute("data-stock") || "0", 10);
          lineStock.textContent = stock + " disponible(s)";
        } else {
          lineStock.textContent = "";
        }
      }
      if (lineStockHint) {
        var qty = parseInt(lineQty && lineQty.value, 10) || 0;
        var stockNow = option && option.value ? parseInt(option.getAttribute("data-stock") || "0", 10) : 0;
        if (isProduct && option && option.value && qty > stockNow) {
          lineStockHint.textContent = "Solo hay " + stockNow + " disponible(s). Si el cliente acepta esperar, elige «Bajo pedido» e indica la fecha estimada.";
          lineStockHint.hidden = false;
        } else {
          lineStockHint.textContent = "";
          lineStockHint.hidden = true;
        }
      }
      if (lineEta && etaInput && !lineEta.value) lineEta.value = etaInput.value;
    };

    var openLineModal = function (row, isNew, trigger) {
      if (!lineDialog || !lineForm || !row) return;
      editingRow = row;
      var option = rowProductOption(row);
      var kind = rowKind(row);
      var keptTax = rowTax(row);
      lineForm.reset();
      var kinds = lineForm.querySelectorAll('input[name="line_kind"]');
      for (var i = 0; i < kinds.length; i++) kinds[i].checked = kinds[i].value === kind;
      if (lineProduct) lineProduct.value = rowProductID(row);
      if (lineDescription) lineDescription.value = fieldValue(row, "description") || (option && option.value ? option.getAttribute("data-desc") || "" : "");
      if (lineQty) lineQty.value = fieldValue(row, "qty") || "1";
      if (linePrice) linePrice.value = fieldValue(row, "price") || (option && option.value ? option.getAttribute("data-price") || "" : "");
      if (lineDiscount) lineDiscount.value = fieldValue(row, "discount") || "";
      if (lineTax) lineTax.value = keptTax;
      if (lineFulfillment) lineFulfillment.value = rowFulfillment(row);
      if (lineEta) lineEta.value = etaInput ? etaInput.value : "";
      if (lineTitle) lineTitle.textContent = isNew ? "Agregar línea" : "Editar línea";
      clearLineError();
      syncLineModal();
      openDialog(lineDialog, trigger || document.activeElement);
      window.setTimeout(function () {
        var focusTarget = kind === "product" ? lineProduct : lineDescription;
        if (focusTarget && focusTarget.focus) focusTarget.focus();
      }, 30);
    };

    var parsePrice = function (value) {
      var raw = String(value || "").trim().replace(/\s/g, "");
      if (!raw) return 0;
      if (raw.indexOf(",") !== -1) raw = raw.replace(/\./g, "").replace(",", ".");
      var n = parseFloat(raw);
      return isNaN(n) ? NaN : n;
    };

    var validateLineValues = function (kind, productID, description, qty, price, discount, fulfillment, eta) {
      if (kind === "product" && !productID) return "Selecciona un producto.";
      if (kind !== "product" && !description) return "Escribe una descripción para el servicio u otro.";
      if (!(qty > 0) || Math.floor(qty) !== qty) return "La cantidad debe ser un número entero mayor que cero.";
      if (isNaN(price) || price <= 0) return "Indica un precio mayor que cero.";
      if (isNaN(discount) || discount < 0) return "El descuento no es válido.";
      if (discount > qty * price) return "El descuento no puede superar el total de la línea.";
      if (fulfillment === "backorder" && !eta) return "Indica la fecha estimada de entrega para el artículo bajo pedido.";
      return "";
    };

    var saveLine = function () {
      if (!editingRow) return;
      var kind = selectedLineKind();
      var productID = kind === "product" && lineProduct ? lineProduct.value : "";
      var option = lineProduct && lineProduct.selectedIndex >= 0 ? lineProduct.options[lineProduct.selectedIndex] : null;
      var description = lineDescription ? lineDescription.value.trim() : "";
      if (kind === "product" && !description && option && option.value) {
        description = option.getAttribute("data-desc") || "";
      }
      var qty = parseFloat(lineQty ? lineQty.value : "0");
      var price = parsePrice(linePrice ? linePrice.value : "");
      var discount = parsePrice(lineDiscount ? lineDiscount.value : "");
      var fulfillment = kind === "product" && lineFulfillment ? lineFulfillment.value : "stock";
      var eta = lineEta && lineEta.value ? lineEta.value : (etaInput ? etaInput.value : "");
      var problem = validateLineValues(kind, productID, description, qty, price, discount, fulfillment, eta);
      if (problem) {
        showLineError(problem);
        return;
      }
      setField(editingRow, "item_kind", kind);
      setField(editingRow, "product_id", productID);
      setField(editingRow, "description", description);
      setField(editingRow, "qty", String(qty));
      setField(editingRow, "price", price.toFixed(2));
      setField(editingRow, "discount", discount > 0 ? discount.toFixed(2) : "");
      setField(editingRow, "tax_kind", kind === "product" ? "gravado" : (lineTax ? lineTax.value : "gravado"));
      setField(editingRow, "fulfillment", fulfillment);
      if (etaInput && fulfillment === "backorder" && eta) etaInput.value = eta;
      closeDialog(lineDialog);
      editingRow = null;
      renderLines();
      updateSummary();
      clearStepError();
    };

    var validateRow = function (row) {
      var kind = rowKind(row);
      var productID = rowProductID(row);
      var description = String(fieldValue(row, "description") || "").trim();
      var qty = parseFloat(fieldValue(row, "qty"));
      var price = rowPrice(row);
      var discount = parsePrice(fieldValue(row, "discount"));
      if (kind === "product" && !productID) return "Selecciona un producto.";
      if (kind !== "product" && !description) return "Escribe una descripción.";
      if (!(qty > 0) || Math.floor(qty) !== qty) return "La cantidad debe ser entera y mayor que cero.";
      if (isNaN(price) || price <= 0) return "Indica un precio mayor que cero.";
      if (isNaN(discount) || discount < 0) return "El descuento no es válido.";
      if (discount > qty * price) return "El descuento supera el total de la línea.";
      return "";
    };

    var validateStep = function (step) {
      clearStepError();
      if (step === 1) {
        var checked = wizardForm ? wizardForm.querySelector('input[name="doc_type"]:checked') : null;
        if (!checked) {
          showStepError(1, "Elige el tipo de documento.");
          return false;
        }
        return true;
      }
      if (step === 2) {
        var activeRows = rows().filter(function (row) { return !isEmptyRow(row); });
        if (!activeRows.length) {
          showStepError(2, "Agrega al menos un producto o servicio.");
          return false;
        }
        for (var i = 0; i < activeRows.length; i++) {
          var problem = validateRow(activeRows[i]);
          if (problem) {
            showStepError(2, "Línea " + (i + 1) + ": " + problem);
            openLineModal(activeRows[i], false, null);
            return false;
          }
        }
        return true;
      }
      if (step === 3) {
        if (hasBackorders() && (!etaInput || !etaInput.value)) {
          showStepError(3, "Indica la fecha estimada de entrega para las líneas bajo pedido.");
          if (etaInput) etaInput.focus();
          return false;
        }
        return true;
      }
      return true;
    };

    var setStep = function (step, focusHeading) {
      currentStep = step;
      steps.forEach(function (section, index) {
        section.classList.toggle("is-active", index + 1 === step);
      });
      tabs.forEach(function (tab) {
        var target = parseInt(tab.getAttribute("data-goto"), 10);
        tab.classList.toggle("is-current", target === step);
        tab.classList.toggle("is-done", target < step);
        tab.disabled = target > maxStep;
        if (target === step) tab.setAttribute("aria-current", "step");
        else tab.removeAttribute("aria-current");
      });
      if (wizardStatus) wizardStatus.textContent = "Paso " + step + " de " + steps.length;
      if (focusHeading) {
        var heading = steps[step - 1] ? steps[step - 1].querySelector("h2") : null;
        if (heading) {
          heading.setAttribute("tabindex", "-1");
          heading.focus();
        }
      }
      updateSummary();
    };

    if (wizardForm) wizardForm.noValidate = true;

    wizard.addEventListener("click", function (event) {
      var target = event.target;
      if (!target || !target.closest) return;
      var next = target.closest("[data-next]");
      if (next) {
        if (validateStep(currentStep)) {
          var nextStep = Math.min(currentStep + 1, steps.length);
          maxStep = Math.max(maxStep, nextStep);
          setStep(nextStep, true);
        }
        return;
      }
      var prev = target.closest("[data-prev]");
      if (prev) {
        setStep(Math.max(1, currentStep - 1), true);
        return;
      }
      var goto = target.closest("[data-goto]");
      if (goto && !goto.disabled) {
        setStep(parseInt(goto.getAttribute("data-goto"), 10), true);
        return;
      }
      var addProduct = target.closest("[data-add-product]");
      var addService = target.closest("[data-add-service]");
      if (addProduct || addService) {
        var row = ensureEmptyRow();
        if (!row) return;
        resetRow(row);
        var kind = addService ? "service" : "product";
        setField(row, "item_kind", kind);
        openLineModal(row, true, addProduct || addService);
      }
    });

    if (lineForm) {
      lineForm.addEventListener("change", function (event) {
        var target = event.target;
        if (target && target.matches && target.matches("[data-line-product]")) {
          var option = target.selectedIndex >= 0 ? target.options[target.selectedIndex] : null;
          if (option && option.value) {
            if (lineDescription && !lineDescription.value.trim()) lineDescription.value = option.getAttribute("data-desc") || "";
            if (linePrice && !linePrice.value.trim()) linePrice.value = option.getAttribute("data-price") || "";
          }
        }
        if (target && target.matches && target.matches("[data-line-qty]")) syncLineModal();
        if (target && target.matches && target.matches("[data-line-fulfillment]")) syncLineModal();
        if (target && target.matches && target.matches("[data-line-eta]") && etaInput) {
          if (lineEta && lineEta.value) etaInput.value = lineEta.value;
        }
        syncLineModal();
      });
      lineForm.addEventListener("input", function (event) {
        var target = event.target;
        if (target && target.matches && (target.matches("[data-line-qty]") || target.matches("[data-line-fulfillment]"))) syncLineModal();
      });
      lineForm.addEventListener("submit", function (event) { event.preventDefault(); saveLine(); });
    }
    if (lineSave) lineSave.addEventListener("click", saveLine);

    if (wizardForm) {
      wizardForm.addEventListener("change", function () { updateSummary(); });
      wizardForm.addEventListener("input", function (event) {
        if (event.target && event.target.matches && event.target.matches("[data-backorder-eta]")) updateSummary();
      });
      wizardForm.addEventListener("submit", function (event) {
        for (var step = 1; step <= 3; step++) {
          if (!validateStep(step)) {
            setStep(step, false);
            event.preventDefault();
            return;
          }
        }
        var submit = wizardForm.querySelector("[data-submit]");
        if (submit) {
          submit.setAttribute("aria-busy", "true");
          submit.textContent = "Guardando…";
        }
      });
    }

    renderLines();
    setStep(currentStep, false);
  }

  // ---- Wizard de importación manual ----
  var manualWizard = document.querySelector("[data-manual-wizard]");
  if (manualWizard) {
    var manualForm = manualWizard.querySelector("[data-manual-form]");
    var manualSteps = Array.prototype.slice.call(manualWizard.querySelectorAll("[data-step]"));
    var manualTabs = Array.prototype.slice.call(manualWizard.querySelectorAll("[data-goto]"));
    var manualStatus = manualWizard.querySelector("[data-wizard-status]");
    var manualLines = manualWizard.querySelector("[data-manual-lines]");
    var manualBody = manualLines ? manualLines.querySelector("tbody") : null;
    var manualList = manualWizard.querySelector("[data-manual-line-list]");
    var manualEmpty = manualWizard.querySelector("[data-manual-line-empty]");
    var manualSummary = manualWizard.querySelector("[data-manual-review-summary]");
    var manualReviewLines = manualWizard.querySelector("[data-manual-review-lines]");
    var manualWarning = manualWizard.querySelector("[data-manual-review-warning]");
    var manualSupplierSelect = manualWizard.querySelector('select[name="supplier_id"]');
    var manualExistingPanel = manualWizard.querySelector("[data-supplier-existing]");
    var manualNewPanel = manualWizard.querySelector("[data-supplier-new]");
    var manualSuggestions = manualWizard.querySelector("[data-supplier-suggestions]");
    var manualSuggestionsEmpty = manualWizard.querySelector("[data-suggestions-empty]");
    var manualCurrent = parseInt(manualWizard.getAttribute("data-start-step") || "1", 10);
    if (!(manualCurrent >= 1 && manualCurrent <= manualSteps.length)) manualCurrent = 1;
    var manualMax = manualCurrent;
    var manualEditing = null;

    var manualDialog = document.getElementById("manual-line-modal");
    var manualLineForm = manualDialog ? manualDialog.querySelector("[data-manual-line-form]") : null;
    var manualLineTitle = manualDialog ? manualDialog.querySelector("[data-manual-line-title]") : null;
    var manualLineError = manualDialog ? manualDialog.querySelector("[data-manual-line-error]") : null;
    var manualExistingFields = manualDialog ? manualDialog.querySelector("[data-manual-existing-fields]") : null;
    var manualCategoryField = manualDialog ? manualDialog.querySelector("[data-manual-category-field]") : null;
    var manualProduct = manualDialog ? manualDialog.querySelector("[data-manual-line-product]") : null;
    var manualName = manualDialog ? manualDialog.querySelector("[data-manual-line-name]") : null;
    var manualCode = manualDialog ? manualDialog.querySelector("[data-manual-line-code]") : null;
    var manualQty = manualDialog ? manualDialog.querySelector("[data-manual-line-qty]") : null;
    var manualUnit = manualDialog ? manualDialog.querySelector("[data-manual-line-unit]") : null;
    var manualPrice = manualDialog ? manualDialog.querySelector("[data-manual-line-price]") : null;
    var manualTotal = manualDialog ? manualDialog.querySelector("[data-manual-line-total]") : null;
    var manualCategory = manualDialog ? manualDialog.querySelector("[data-manual-line-category]") : null;
    var manualNotes = manualDialog ? manualDialog.querySelector("[data-manual-line-notes]") : null;
    var manualSave = manualDialog ? manualDialog.querySelector("[data-manual-line-save]") : null;

    var manualMake = function (tag, className, text) {
      var el = document.createElement(tag);
      if (className) el.className = className;
      if (text !== undefined && text !== null) el.textContent = text;
      return el;
    };
    var manualField = function (row, name) { return row ? row.querySelector('[name="' + name + '"]') : null; };
    var manualValue = function (row, name) {
      var el = manualField(row, name);
      return el ? el.value : "";
    };
    var manualSet = function (row, name, value) {
      var el = manualField(row, name);
      if (el) el.value = value;
    };
    var manualNum = function (value) {
      var raw = String(value || "").trim().replace(/\s/g, "");
      if (!raw) return 0;
      if (raw.indexOf(",") !== -1) raw = raw.replace(/\./g, "").replace(",", ".");
      var n = parseFloat(raw);
      return isNaN(n) ? 0 : n;
    };
    var manualMoney = function (value) { return "$" + value.toFixed(2); };
    var manualRows = function () { return manualBody ? Array.prototype.slice.call(manualBody.rows) : []; };
    var manualKind = function (row) { return manualValue(row, "item_kind") || "existing"; };
    var manualProductOption = function (row) {
      var select = manualField(row, "product_id");
      return select && select.selectedIndex >= 0 ? select.options[select.selectedIndex] : null;
    };
    var manualRowEmpty = function (row) {
      if (!row) return true;
      var qty = String(manualValue(row, "qty") || "1").trim() || "1";
      return !manualValue(row, "product_id") && !String(manualValue(row, "name") || "").trim() &&
        !String(manualValue(row, "price") || "").trim() && !String(manualValue(row, "notes") || "").trim() &&
        qty === "1";
    };
    var manualResetRow = function (row) {
      if (!row) return;
      manualSet(row, "item_kind", "existing");
      manualSet(row, "product_id", "");
      manualSet(row, "name", "");
      manualSet(row, "item_code", "");
      manualSet(row, "qty", "1");
      manualSet(row, "unit", "");
      manualSet(row, "price", "");
      manualSet(row, "line_total", "");
      manualSet(row, "category_id", "");
      manualSet(row, "notes", "");
    };
    var manualFindEmpty = function () {
      var all = manualRows();
      for (var i = 0; i < all.length; i++) if (manualRowEmpty(all[i])) return all[i];
      return null;
    };
    var manualEnsureRow = function () {
      var row = manualFindEmpty();
      if (row) return row;
      var last = manualBody && manualBody.rows.length ? manualBody.rows[manualBody.rows.length - 1] : null;
      if (!last) return null;
      row = last.cloneNode(true);
      manualResetRow(row);
      manualBody.appendChild(row);
      return row;
    };
    var manualSelectedMode = function () {
      var checked = manualForm ? manualForm.querySelector('input[name="supplier_mode"]:checked') : null;
      return checked ? checked.value : "existing";
    };
    var manualSupplierLabel = function () {
      if (manualSelectedMode() === "new") {
        var name = manualForm.querySelector('input[name="vendor"]');
        return name && name.value.trim() ? name.value.trim() : "Proveedor nuevo";
      }
      if (!manualSupplierSelect || !manualSupplierSelect.selectedOptions[0]) return "Sin proveedor";
      return manualSupplierSelect.selectedOptions[0].textContent || "Sin proveedor";
    };
    var manualInvoiceLabel = function () {
      var input = manualForm ? manualForm.querySelector('input[name="invoice_number"]') : null;
      return input && input.value.trim() ? input.value.trim() : "Sin número";
    };
    var manualDateLabel = function () {
      var input = manualForm ? manualForm.querySelector('input[name="receipt_date"]') : null;
      return input && input.value ? input.value : "—";
    };
    var manualTotalValue = function () {
      var total = 0;
      manualRows().forEach(function (row) {
        if (manualRowEmpty(row)) return;
        var qty = parseFloat(manualValue(row, "qty")) || 0;
        var price = manualNum(manualValue(row, "price"));
        total += qty * price;
      });
      return total;
    };

    var manualSyncSupplier = function () {
      var mode = manualSelectedMode();
      if (manualExistingPanel) manualExistingPanel.hidden = mode !== "existing";
      if (manualNewPanel) manualNewPanel.hidden = mode !== "new";
      if (manualSuggestions) manualSuggestions.hidden = mode !== "existing";
      var supplierID = manualSupplierSelect ? manualSupplierSelect.value : "";
      var chips = manualSuggestions ? manualSuggestions.querySelectorAll("[data-suggestion]") : [];
      var shown = 0;
      for (var i = 0; i < chips.length; i++) {
        var match = mode === "existing" && supplierID && chips[i].getAttribute("data-supplier-id") === supplierID;
        chips[i].hidden = !match;
        if (match) shown++;
      }
      if (manualSuggestionsEmpty) manualSuggestionsEmpty.hidden = shown > 0 || mode !== "existing" || !supplierID;
    };

    var manualBuildCard = function (row) {
      var kind = manualKind(row);
      var option = manualProductOption(row);
      var name = String(manualValue(row, "name") || "").trim();
      if (!name && option && option.value) name = option.getAttribute("data-name") || option.textContent || "Producto";
      if (!name) name = "Producto nuevo";
      var code = String(manualValue(row, "item_code") || "").trim();
      if (!code && option && option.value) code = option.getAttribute("data-sku") || "";
      var qty = parseFloat(manualValue(row, "qty")) || 0;
      var price = manualNum(manualValue(row, "price"));
      var total = manualNum(manualValue(row, "line_total"));
      if (!total) total = qty * price;
      var card = manualMake("article", "line-card");
      var main = manualMake("div", "line-card-main");
      var top = manualMake("div", "line-card-top");
      top.appendChild(manualMake("span", "sku", code || "—"));
      top.appendChild(manualMake("span", "line-card-title", name));
      top.appendChild(manualMake("span", "tag", kind === "new" ? "nuevo" : "catálogo"));
      main.appendChild(top);
      main.appendChild(manualMake("div", "line-card-meta",
        qty + " × " + manualMoney(price) + " · " + (manualValue(row, "unit") || "und")));
      var actions = manualMake("div", "line-card-actions");
      var edit = manualMake("button", "btn btn-soft btn-sm", "Editar");
      edit.type = "button";
      edit.addEventListener("click", function () { manualOpen(row, false, edit); });
      var remove = manualMake("button", "btn btn-ghost btn-sm danger-text", "Quitar");
      remove.type = "button";
      remove.addEventListener("click", function () {
        manualResetRow(row);
        manualRender();
        manualUpdate();
      });
      actions.appendChild(edit);
      actions.appendChild(remove);
      card.appendChild(main);
      card.appendChild(manualMake("div", "line-card-total", manualMoney(total)));
      card.appendChild(actions);
      return card;
    };

    var manualRender = function () {
      if (!manualList) return;
      while (manualList.firstChild) manualList.removeChild(manualList.firstChild);
      var count = 0;
      manualRows().forEach(function (row) {
        if (manualRowEmpty(row)) return;
        count++;
        manualList.appendChild(manualBuildCard(row));
      });
      if (manualEmpty) manualEmpty.hidden = count > 0;
    };

    var manualClearError = function () {
      if (!manualLineError) return;
      manualLineError.textContent = "";
      manualLineError.hidden = true;
    };
    var manualShowError = function (message) {
      if (!manualLineError) return;
      manualLineError.textContent = message;
      manualLineError.hidden = false;
    };
    var manualSelectedKind = function () {
      var checked = manualLineForm ? manualLineForm.querySelector('input[name="manual_line_kind"]:checked') : null;
      return checked ? checked.value : "existing";
    };
    var manualSyncModal = function () {
      if (!manualLineForm) return;
      var kind = manualSelectedKind();
      if (manualExistingFields) manualExistingFields.hidden = kind !== "existing";
      if (manualCategoryField) manualCategoryField.hidden = kind !== "new";
      if (manualProduct && kind !== "existing") manualProduct.value = "";
    };
    var manualOpen = function (row, isNew, trigger) {
      if (!manualDialog || !manualLineForm || !row) return;
      manualEditing = row;
      var kind = manualKind(row);
      var option = manualProductOption(row);
      manualLineForm.reset();
      var kinds = manualLineForm.querySelectorAll('input[name="manual_line_kind"]');
      for (var i = 0; i < kinds.length; i++) kinds[i].checked = kinds[i].value === kind;
      if (manualProduct) manualProduct.value = manualValue(row, "product_id");
      if (manualName) manualName.value = manualValue(row, "name") || (option && option.value ? option.getAttribute("data-name") || "" : "");
      if (manualCode) manualCode.value = manualValue(row, "item_code") || (option && option.value ? option.getAttribute("data-sku") || "" : "");
      if (manualQty) manualQty.value = manualValue(row, "qty") || "1";
      if (manualUnit) manualUnit.value = manualValue(row, "unit") || "";
      if (manualPrice) manualPrice.value = manualValue(row, "price") || (option && option.value ? option.getAttribute("data-price") || "" : "");
      if (manualTotal) manualTotal.value = manualValue(row, "line_total") || "";
      if (manualCategory) manualCategory.value = manualValue(row, "category_id") || (option && option.value ? option.getAttribute("data-category") || "" : "");
      if (manualNotes) manualNotes.value = manualValue(row, "notes") || "";
      if (manualLineTitle) manualLineTitle.textContent = isNew ? "Agregar producto" : "Editar producto";
      manualClearError();
      manualSyncModal();
      openDialog(manualDialog, trigger || document.activeElement);
    };

    var manualSaveLine = function () {
      if (!manualEditing) return;
      var kind = manualSelectedKind();
      var productID = kind === "existing" && manualProduct ? manualProduct.value : "";
      var option = manualProduct && manualProduct.selectedIndex >= 0 ? manualProduct.options[manualProduct.selectedIndex] : null;
      var name = manualName ? manualName.value.trim() : "";
      if (kind === "existing" && !productID) { manualShowError("Selecciona un producto del catálogo."); return; }
      if (!name && option && option.value) name = option.getAttribute("data-name") || "";
      if (!name) { manualShowError("Escribe el nombre del producto."); return; }
      var qty = parseFloat(manualQty ? manualQty.value : "0");
      var price = manualNum(manualPrice ? manualPrice.value : "");
      if (!(qty > 0) || Math.floor(qty) !== qty) { manualShowError("La cantidad debe ser un entero mayor que cero."); return; }
      if (price <= 0) { manualShowError("Indica un precio mayor que cero."); return; }
      var total = manualTotal && manualTotal.value.trim() ? manualNum(manualTotal.value) : qty * price;
      manualSet(manualEditing, "item_kind", kind);
      manualSet(manualEditing, "product_id", productID);
      manualSet(manualEditing, "name", name);
      manualSet(manualEditing, "item_code", manualCode ? manualCode.value.trim() : "");
      manualSet(manualEditing, "qty", String(qty));
      manualSet(manualEditing, "unit", manualUnit ? manualUnit.value.trim() : "");
      manualSet(manualEditing, "price", price.toFixed(2));
      manualSet(manualEditing, "line_total", total.toFixed(2));
      manualSet(manualEditing, "category_id", kind === "new" && manualCategory ? manualCategory.value : (option && option.value ? option.getAttribute("data-category") || "" : ""));
      manualSet(manualEditing, "notes", manualNotes ? manualNotes.value.trim() : "");
      closeDialog(manualDialog);
      manualEditing = null;
      manualRender();
      manualUpdate();
    };

    var manualValidateRow = function (row) {
      var kind = manualKind(row);
      if (kind === "existing" && !manualValue(row, "product_id")) return "Selecciona el producto.";
      if (!String(manualValue(row, "name") || "").trim()) return "Escribe el nombre.";
      var qty = parseFloat(manualValue(row, "qty"));
      if (!(qty > 0) || Math.floor(qty) !== qty) return "La cantidad debe ser entera y mayor que cero.";
      if (manualNum(manualValue(row, "price")) <= 0) return "Indica un precio mayor que cero.";
      return "";
    };

    var manualShowStepError = function (step, message) {
      manualSteps.forEach(function (section, index) {
        var error = section.querySelector("[data-step-error]");
        if (error) error.textContent = index + 1 === step ? message : "";
      });
    };
    var manualValidate = function (step) {
      manualShowStepError(0, "");
      if (step === 1) {
        if (manualSelectedMode() === "existing" && (!manualSupplierSelect || !manualSupplierSelect.value)) {
          manualShowStepError(1, "Selecciona un proveedor existente o elige «Proveedor nuevo».");
          return false;
        }
        if (manualSelectedMode() === "new") {
          var vendor = manualForm.querySelector('input[name="vendor"]');
          if (!vendor || !vendor.value.trim()) {
            manualShowStepError(1, "Escribe el nombre del proveedor nuevo.");
            return false;
          }
        }
      }
      if (step === 2) {
        var subtotal = manualForm.querySelector('input[name="subtotal"]');
        var tax = manualForm.querySelector('input[name="tax"]');
        var total = manualForm.querySelector('input[name="total"]');
        if ((subtotal && subtotal.value && isNaN(manualNum(subtotal.value))) ||
            (tax && tax.value && isNaN(manualNum(tax.value))) ||
            (total && total.value && isNaN(manualNum(total.value)))) {
          manualShowStepError(2, "Revisa los montos: deben ser números.");
          return false;
        }
      }
      if (step === 3) {
        var active = manualRows().filter(function (row) { return !manualRowEmpty(row); });
        if (!active.length) {
          manualShowStepError(3, "Agrega al menos un producto.");
          return false;
        }
        for (var i = 0; i < active.length; i++) {
          var problem = manualValidateRow(active[i]);
          if (problem) {
            manualShowStepError(3, "Línea " + (i + 1) + ": " + problem);
            manualOpen(active[i], false, null);
            return false;
          }
        }
      }
      return true;
    };

    var manualUpdate = function () {
      var active = manualRows().filter(function (row) { return !manualRowEmpty(row); });
      if (manualSummary) {
        while (manualSummary.firstChild) manualSummary.removeChild(manualSummary.firstChild);
        var summary = [
          ["Proveedor", manualSupplierLabel()],
          ["Factura", manualInvoiceLabel()],
          ["Fecha", manualDateLabel()],
          ["Productos", String(active.length)],
          ["Total estimado", manualMoney(manualTotalValue())]
        ];
        summary.forEach(function (item) {
          var box = manualMake("div", "review-item");
          box.appendChild(manualMake("span", "", item[0]));
          box.appendChild(manualMake("strong", "", item[1]));
          manualSummary.appendChild(box);
        });
      }
      if (manualReviewLines) {
        while (manualReviewLines.firstChild) manualReviewLines.removeChild(manualReviewLines.firstChild);
        active.forEach(function (row) {
          var option = manualProductOption(row);
          var kind = manualKind(row);
          var name = String(manualValue(row, "name") || "").trim() ||
            (option && option.value ? option.getAttribute("data-name") : "") || "Producto";
          var code = manualValue(row, "item_code") || (option && option.value ? option.getAttribute("data-sku") : "") || "—";
          var qty = parseFloat(manualValue(row, "qty")) || 0;
          var price = manualNum(manualValue(row, "price"));
          var line = manualMake("div", "review-line");
          var info = manualMake("div", "");
          info.appendChild(manualMake("strong", "", code + " · " + name));
          info.appendChild(manualMake("small", "", qty + " × " + manualMoney(price) + " · " + (kind === "new" ? "nuevo" : "catálogo")));
          line.appendChild(info);
          line.appendChild(manualMake("span", "review-line-total", manualMoney(manualNum(manualValue(row, "line_total")) || qty * price)));
          manualReviewLines.appendChild(line);
        });
      }
      if (manualWarning) {
        if (!active.length) manualWarning.textContent = "Agrega al menos un producto antes de confirmar.";
        else manualWarning.textContent = "";
      }
    };

    var manualSetStep = function (step, focusHeading) {
      manualCurrent = step;
      manualSteps.forEach(function (section, index) {
        section.classList.toggle("is-active", index + 1 === step);
      });
      manualTabs.forEach(function (tab) {
        var target = parseInt(tab.getAttribute("data-goto"), 10);
        tab.classList.toggle("is-current", target === step);
        tab.classList.toggle("is-done", target < step);
        tab.disabled = target > manualMax;
        if (target === step) tab.setAttribute("aria-current", "step");
        else tab.removeAttribute("aria-current");
      });
      if (manualStatus) manualStatus.textContent = "Paso " + step + " de " + manualSteps.length;
      if (focusHeading) {
        var heading = manualSteps[step - 1] ? manualSteps[step - 1].querySelector("h2") : null;
        if (heading) { heading.setAttribute("tabindex", "-1"); heading.focus(); }
      }
      manualUpdate();
    };

    if (manualForm) manualForm.noValidate = true;

    manualWizard.addEventListener("click", function (event) {
      var target = event.target;
      if (!target || !target.closest) return;
      var next = target.closest("[data-next]");
      if (next) {
        if (manualValidate(manualCurrent)) {
          var nextStep = Math.min(manualCurrent + 1, manualSteps.length);
          manualMax = Math.max(manualMax, nextStep);
          manualSetStep(nextStep, true);
        }
        return;
      }
      var prev = target.closest("[data-prev]");
      if (prev) { manualSetStep(Math.max(1, manualCurrent - 1), true); return; }
      var goto = target.closest("[data-goto]");
      if (goto && !goto.disabled) { manualSetStep(parseInt(goto.getAttribute("data-goto"), 10), true); return; }
      var addExisting = target.closest("[data-manual-add-existing]");
      var addNew = target.closest("[data-manual-add-new]");
      if (addExisting || addNew) {
        var row = manualEnsureRow();
        if (!row) return;
        manualResetRow(row);
        manualSet(row, "item_kind", addNew ? "new" : "existing");
        manualOpen(row, true, addExisting || addNew);
        return;
      }
      var chip = target.closest("[data-suggestion]");
      if (chip) {
        var chipRow = manualEnsureRow();
        if (!chipRow) return;
        manualResetRow(chipRow);
        manualSet(chipRow, "item_kind", "existing");
        manualSet(chipRow, "product_id", chip.getAttribute("data-product-id"));
        manualSet(chipRow, "name", chip.getAttribute("data-name"));
        manualSet(chipRow, "item_code", chip.getAttribute("data-code"));
        manualSet(chipRow, "price", chip.getAttribute("data-price"));
        manualOpen(chipRow, true, chip);
      }
    });

    manualWizard.addEventListener("change", function (event) {
      var target = event.target;
      if (target && target.name === "supplier_mode") manualSyncSupplier();
      if (target && target.name === "supplier_id") manualSyncSupplier();
      manualUpdate();
    });
    manualWizard.addEventListener("input", function () { manualUpdate(); });

    if (manualLineForm) {
      manualLineForm.addEventListener("change", function (event) {
        var target = event.target;
        if (target && target.matches && target.matches("[data-manual-line-product]")) {
          var option = target.selectedIndex >= 0 ? target.options[target.selectedIndex] : null;
          if (option && option.value) {
            if (manualName && !manualName.value.trim()) manualName.value = option.getAttribute("data-name") || "";
            if (manualPrice && !manualPrice.value.trim()) manualPrice.value = option.getAttribute("data-price") || "";
            if (manualCategory && !manualCategory.value) manualCategory.value = option.getAttribute("data-category") || "";
          }
        }
        manualSyncModal();
      });
      manualLineForm.addEventListener("submit", function (event) { event.preventDefault(); manualSaveLine(); });
    }
    if (manualSave) manualSave.addEventListener("click", manualSaveLine);

    if (manualForm) {
      manualForm.addEventListener("submit", function (event) {
        for (var step = 1; step <= 3; step++) {
          if (!manualValidate(step)) {
            manualSetStep(step, false);
            event.preventDefault();
            return;
          }
        }
        var submit = manualForm.querySelector("[data-submit]");
        if (submit) {
          submit.setAttribute("aria-busy", "true");
          submit.textContent = "Guardando…";
        }
      });
    }

    manualSyncSupplier();
    manualRender();
    manualSetStep(manualCurrent, false);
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
