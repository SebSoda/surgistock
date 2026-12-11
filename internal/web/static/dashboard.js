// Panel de control: alterna los períodos sin recargar la página.
// Los datos llegan del servidor en un bloque JSON; el gráfico se dibuja con
// SVG puro y la tabla se reconstruye con DOM seguro (textContent).
(function () {
  "use strict";

  var dataNode = document.getElementById("panel-data");
  var chartNode = document.getElementById("panel-chart");
  var tableNode = document.getElementById("panel-movements");
  var topNode = document.getElementById("panel-top");
  var trendNode = document.getElementById("panel-trend");
  var subNode = document.getElementById("panel-movements-sub");
  var topSubNode = document.getElementById("panel-top-sub");
  if (!dataNode || !chartNode || !tableNode || !topNode) {
    return;
  }

  var periods;
  try {
    periods = JSON.parse(dataNode.textContent || "[]");
  } catch (err) {
    return;
  }
  if (!periods.length) {
    return;
  }

  var byKey = {};
  periods.forEach(function (period) {
    byKey[period.key] = period;
  });

  var labels = {
    week: "la semana",
    month: "el mes",
    year: "el año",
  };
  var subtitles = {
    week: "Movimientos de los últimos 7 días",
    month: "Movimientos de los últimos 30 días",
    year: "Movimientos de los últimos 12 meses",
  };
  var SVG_NS = "http://www.w3.org/2000/svg";

  function svgEl(name, attrs) {
    var node = document.createElementNS(SVG_NS, name);
    if (attrs) {
      Object.keys(attrs).forEach(function (key) {
        node.setAttribute(key, attrs[key]);
      });
    }
    return node;
  }

  function firstLetter(name) {
    var clean = (name || "").trim();
    return clean ? clean.charAt(0).toUpperCase() : "?";
  }

  function thumb(image, name, extraClass) {
    var box = document.createElement("span");
    box.className = "product-thumb" + (extraClass ? " " + extraClass : "");
    if (image) {
      var img = document.createElement("img");
      img.src = "/uploads/" + image;
      img.alt = "";
      img.loading = "lazy";
      box.appendChild(img);
    } else {
      var letter = document.createElement("span");
      letter.textContent = firstLetter(name);
      box.appendChild(letter);
    }
    return box;
  }

  function niceMax(value) {
    if (value <= 4) {
      return 4;
    }
    var magnitude = Math.pow(10, Math.floor(Math.log10(value)));
    var normalized = value / magnitude;
    var step = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10;
    return step * magnitude;
  }

  function barPath(x, y, width, height, radius) {
    if (height <= 0 || width <= 0) {
      return "";
    }
    var r = Math.min(radius, height, width / 2);
    return "M" + x + "," + (y + height) +
      " L" + x + "," + (y + r) +
      " Q" + x + "," + y + " " + (x + r) + "," + y +
      " L" + (x + width - r) + "," + y +
      " Q" + (x + width) + "," + y + " " + (x + width) + "," + (y + r) +
      " L" + (x + width) + "," + (y + height) + " Z";
  }

  function renderChart(series) {
    chartNode.textContent = "";
    var width = 680;
    var height = 260;
    var pad = { top: 14, right: 12, bottom: 30, left: 40 };
    var plotW = width - pad.left - pad.right;
    var plotH = height - pad.top - pad.bottom;

    var max = 0;
    series.forEach(function (point) {
      if (point.in > max) max = point.in;
      if (point.out > max) max = point.out;
    });
    max = niceMax(max);

    var svg = svgEl("svg", {
      viewBox: "0 0 " + width + " " + height,
      role: "img",
      "aria-label": "Barras de entradas y salidas por período",
      preserveAspectRatio: "xMidYMid meet",
    });

    var ticks = 4;
    for (var t = 0; t <= ticks; t++) {
      var yValue = (max / ticks) * t;
      var y = pad.top + plotH - (plotH * t) / ticks;
      svg.appendChild(svgEl("line", {
        x1: pad.left,
        y1: y,
        x2: width - pad.right,
        y2: y,
        class: "chart-grid",
      }));
      var label = svgEl("text", {
        x: pad.left - 8,
        y: y + 3,
        class: "chart-axis",
        "text-anchor": "end",
      });
      label.textContent = Math.round(yValue);
      svg.appendChild(label);
    }

    var count = series.length || 1;
    var step = plotW / count;
    var barW = Math.max(4, Math.min(26, step * 0.3));
    var labelEvery = count > 20 ? 5 : count > 12 ? 2 : 1;

    var tooltip = document.createElement("div");
    tooltip.className = "panel-chart-tooltip";
    tooltip.setAttribute("role", "status");

    function moveTooltip(event) {
      var rect = chartNode.getBoundingClientRect();
      var x = event.clientX - rect.left;
      var y = event.clientY - rect.top;
      var left = x + 14;
      if (left + tooltip.offsetWidth > rect.width) {
        left = x - tooltip.offsetWidth - 14;
      }
      tooltip.style.left = Math.max(8, left) + "px";
      tooltip.style.top = Math.max(8, y - tooltip.offsetHeight - 12) + "px";
    }

    function showTooltip(event, point) {
      tooltip.textContent = "";
      var head = document.createElement("strong");
      head.textContent = point.label;
      var inRow = document.createElement("span");
      inRow.className = "tooltip-in";
      inRow.textContent = "Entradas: " + point.in;
      var outRow = document.createElement("span");
      outRow.className = "tooltip-out";
      outRow.textContent = "Salidas: " + point.out;
      tooltip.appendChild(head);
      tooltip.appendChild(inRow);
      tooltip.appendChild(outRow);
      tooltip.classList.add("is-visible");
      moveTooltip(event);
    }

    function hideTooltip() {
      tooltip.classList.remove("is-visible");
    }

    series.forEach(function (point, index) {
      var cx = pad.left + step * (index + 0.5);
      var inH = (point.in / max) * plotH;
      var outH = (point.out / max) * plotH;
      var baseY = pad.top + plotH;

      var barIn = svgEl("path", {
        d: barPath(cx - barW - 1, baseY - inH, barW, inH, 5),
        class: "chart-bar chart-bar-in",
      });
      var titleIn = svgEl("title");
      titleIn.textContent = point.label + " · Entradas: " + point.in;
      barIn.appendChild(titleIn);
      barIn.addEventListener("mouseenter", function (event) { showTooltip(event, point); });
      barIn.addEventListener("mousemove", moveTooltip);
      barIn.addEventListener("mouseleave", hideTooltip);
      svg.appendChild(barIn);

      var barOut = svgEl("path", {
        d: barPath(cx + 1, baseY - outH, barW, outH, 5),
        class: "chart-bar chart-bar-out",
      });
      var titleOut = svgEl("title");
      titleOut.textContent = point.label + " · Salidas: " + point.out;
      barOut.appendChild(titleOut);
      barOut.addEventListener("mouseenter", function (event) { showTooltip(event, point); });
      barOut.addEventListener("mousemove", moveTooltip);
      barOut.addEventListener("mouseleave", hideTooltip);
      svg.appendChild(barOut);

      if (index % labelEvery === 0) {
        var tick = svgEl("text", {
          x: cx,
          y: height - 10,
          class: "chart-axis",
          "text-anchor": "middle",
        });
        tick.textContent = point.label;
        svg.appendChild(tick);
      }
    });

    chartNode.appendChild(svg);
    chartNode.appendChild(tooltip);
  }

  function cell(row, className) {
    var td = document.createElement("td");
    if (className) td.className = className;
    row.appendChild(td);
    return td;
  }

  function renderTable(movements) {
    tableNode.textContent = "";
    if (!movements || !movements.length) {
      var empty = document.createElement("tr");
      var emptyCell = cell(empty, "muted small");
      emptyCell.colSpan = 5;
      emptyCell.textContent = "Sin movimientos registrados en el período.";
      tableNode.appendChild(empty);
      return;
    }

    movements.forEach(function (movement) {
      var row = document.createElement("tr");
      row.className = "row-link";
      row.setAttribute("data-row-href", "/productos/" + movement.product_id);
      row.tabIndex = 0;

      var productCell = cell(row);
      var wrap = document.createElement("div");
      wrap.className = "movement-product";
      wrap.appendChild(thumb(movement.image, movement.name, "sm"));
      var copy = document.createElement("div");
      copy.className = "movement-copy";
      var link = document.createElement("a");
      link.href = "/productos/" + movement.product_id;
      var strong = document.createElement("strong");
      strong.textContent = movement.name;
      link.appendChild(strong);
      copy.appendChild(link);
      wrap.appendChild(copy);
      productCell.appendChild(wrap);

      cell(row, "mono small nowrap").textContent = movement.sku || "—";
      cell(row, "small").textContent = movement.category || "—";
      cell(row, "mono small").textContent = movement.lot || "—";
      cell(row, "small nowrap").textContent = movement.date;
      cell(row, "right mono strong").textContent = movement.quantity;

      var statusCell = cell(row);
      var tag = document.createElement("span");
      tag.className = "tag tone-" + movement.tone;
      tag.textContent = movement.type_label;
      statusCell.appendChild(tag);

      cell(row, "small").textContent = movement.destination || "—";
      tableNode.appendChild(row);
    });
  }

  function renderTop(top, key) {
    topNode.textContent = "";
    if (!top || !top.product_id) {
      var empty = document.createElement("div");
      empty.className = "top-empty";
      var icon = document.createElement("span");
      icon.className = "top-empty-icon";
      icon.setAttribute("aria-hidden", "true");
      icon.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3v18h18"/><path d="m7 14 4-4 3 3 5-6"/></svg>';
      var text = document.createElement("p");
      text.className = "muted small";
      text.textContent = "Todavía no hay salidas en este período.";
      var hint = document.createElement("span");
      hint.className = "top-empty-hint";
      hint.textContent = "Cuando registres consumo o entregas, aquí verás el insumo con mayor rotación.";
      empty.appendChild(icon);
      empty.appendChild(text);
      empty.appendChild(hint);
      topNode.appendChild(empty);
      trendNode.className = "trend-neutral";
      trendNode.textContent = "Sin comparación";
      return;
    }

    var visual = document.createElement("div");
    visual.className = "top-visual";
    if (top.image) {
      var img = document.createElement("img");
      img.src = "/uploads/" + top.image;
      img.alt = "";
      visual.appendChild(img);
    } else {
      var bigLetter = document.createElement("span");
      bigLetter.className = "top-letter";
      bigLetter.textContent = firstLetter(top.name);
      visual.appendChild(bigLetter);
    }

    var body = document.createElement("div");
    body.className = "top-body";

    var tag = document.createElement("span");
    tag.className = "tag tag-primary";
    tag.textContent = top.outgoing + " salidas";
    body.appendChild(tag);

    var title = document.createElement("h3");
    var link = document.createElement("a");
    link.href = "/productos/" + top.product_id;
    link.textContent = top.name;
    title.appendChild(link);
    body.appendChild(title);

    var category = document.createElement("p");
    category.className = "muted small";
    category.textContent = top.category || "";
    body.appendChild(category);

    var meta = document.createElement("div");
    meta.className = "top-meta";
    var stock = document.createElement("span");
    stock.textContent = "Stock ";
    var stockValue = document.createElement("strong");
    stockValue.textContent = top.stock + " u.";
    stock.appendChild(stockValue);
    meta.appendChild(stock);
    if (top.price) {
      var price = document.createElement("span");
      price.textContent = "Precio ";
      var priceValue = document.createElement("strong");
      priceValue.textContent = "$" + top.price;
      price.appendChild(priceValue);
      meta.appendChild(price);
    }
    body.appendChild(meta);

    var action = document.createElement("a");
    action.className = "btn btn-soft btn-sm";
    action.href = "/productos/" + top.product_id;
    action.textContent = "Ver ficha";
    body.appendChild(action);

    topNode.appendChild(visual);
    topNode.appendChild(body);

    if (top.has_trend) {
      var up = top.trend >= 0;
      trendNode.className = up ? "trend-up" : "trend-down";
      trendNode.textContent = (up ? "+" : "") + top.trend + "% vs período anterior";
    } else {
      trendNode.className = "trend-neutral";
      trendNode.textContent = "Sin comparación";
    }

    if (topSubNode) {
      topSubNode.textContent = "Insumo más usado en " + (labels[key] || "el período");
    }
  }

  function activate(key) {
    var period = byKey[key];
    if (!period) {
      return;
    }
    document.querySelectorAll("[data-panel-period]").forEach(function (button) {
      var on = button.getAttribute("data-panel-period") === key;
      button.classList.toggle("on", on);
      button.setAttribute("aria-pressed", on ? "true" : "false");
    });
    if (subNode) subNode.textContent = subtitles[key] || "";
    renderChart(period.series || []);
    renderTable(period.movements || []);
    renderTop(period.top || null, key);
  }

  document.querySelectorAll("[data-panel-period]").forEach(function (button) {
    button.addEventListener("click", function () {
      activate(button.getAttribute("data-panel-period"));
    });
  });

  activate("week");
})();
