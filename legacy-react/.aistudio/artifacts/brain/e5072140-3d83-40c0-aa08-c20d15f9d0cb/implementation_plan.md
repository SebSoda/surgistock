# Plan de Implementación: Sistema de Inventario Quirúrgico (SurgiStock v2)

Este plan detalla los ajustes y nuevas funcionalidades para el sistema de inventario quirúrgico conforme a las respuestas y requerimientos solicitados.

---

## 1. Arquitectura de Datos y Tipos (`/src/types.ts`)
- **Campos del Producto:**
  - `id`: Identificador único.
  - `sku`: Código de referencia generado automáticamente (`[CatPrefix]-[SubPrefix]-[Secuencia >= 1000]`), con opción de desbloqueo/edición manual.
  - `name`: Nombre / descripción base del equipo o instrumental.
  - `category`: Categoría principal.
  - `subcategory`: Subcategoría (opcionalmente vacía si está anexado directamente a la categoría principal).
  - `stock`: Cantidad física en inventario.
  - `priceUsd`: Precio de venta en dólares USD (`number | null`).
  - `exchangeRate`: Tasa de cambio USD aplicable o global.
  - `isForSale`: Booleano derivado (`true` si tiene precio > 0, `false` si es "No especificado").
  - `compatibleProductIds`: Array de IDs de productos de inventario vinculados como compatibles.
  - `compatibilityCustomNote`: Notas adicionales o modelos externos (ej. `FOR BJ3602-B-90`).
  - `createdAt`, `updatedAt`: Fechas de registro y auditoría.
- **Configuración Global (`AppSettings`):**
  - `usdExchangeRate`: Tasa de cambio dólar configurable (ej. para conversión a moneda local en pantalla).
  - `currencySymbol`: Símbolo de moneda local (ej. `Bs.`, `$`, `COP`).

---

## 2. Generación Automatizada de Códigos SKU
- **Algoritmo de prefijos:**
  - Prefijo de Categoría: Dos letras extraídas de las palabras principales (ej. `Equipos de Poder` $\rightarrow$ `EP`, `Esterilización` $\rightarrow$ `ES`).
  - Prefijo de Subcategoría: Dos letras extraídas del nombre (ej. `Consolas` $\rightarrow$ `CO`, `Piezas de Mano` $\rightarrow$ `PM`, `Aditamentos de Corte` $\rightarrow$ `AC`). Si no tiene subcategoría, usa `GEN`.
  - Número secuencial: Inicia en `1000`. Se calcula el número máximo existente con ese prefijo y se incrementa (`EP-CO-1000`, `EP-CO-1001`, etc.).
- **Experiencia de usuario en el formulario:**
  - El SKU se autocompleta en vivo tan pronto se seleccionan categoría y subcategoría.
  - Incluye un botón para desbloquear y personalizar si el hospital maneja un código de serie específico.

---

## 3. Creación Diferida de Categorías en el Formulario
- En la pantalla de nuevo producto, si el usuario escribe una nueva categoría o subcategoría con "+ Crear nueva...", esta **no** se inyecta en el estado global ni en `localStorage` inmediatamente.
- Se mantiene como estado borrador/pendiente (`pendingCategory`, `pendingSubcategory`).
- Solo al presionar **"Guardar Producto"**, se registra formalmente la nueva categoría en el catálogo global y se asocia el producto.

---

## 4. Módulo Dedicado de Gestión de Categorías (Menú Superior)
- Nueva sección accesible desde la barra superior: **"Gestión de Categorías"**.
- Capacidades del módulo:
  - **Árbol de Categorías & Subcategorías**: Visualización completa con contador de productos en cada una.
  - **Renombrar**: Editar nombres de categorías o subcategorías sin romper la relación con los productos existentes.
  - **Eliminar Subcategoría con Reasignación Segura**: Al eliminar una subcategoría con productos asociados, se presenta un diálogo para:
    1. Anexar los productos directamente a la categoría principal.
    2. Mover los productos a otra subcategoría existente.
  - **Mover Productos entre Categorías**: Herramienta de transferencia para seleccionar productos y cambiarlos de categoría/subcategoría en lote o individualmente.
  - **Crear Categorías y Subcategorías maestras**: Permite organizar la taxonomía independientemente de los productos.

---

## 5. Gestión de Costos, Tasa Dólar y Estado de Venta
- **Entrada de Precio en USD:**
  - Campo numérico para precio en dólares.
  - Si no se especifica o se deja vacío:
    - Estado de venta: **"No especificado"**.
    - Etiqueta visible: **"No disponible para la venta"** (en catálogo y ficha).
  - Si se ingresa un valor:
    - Muestra el precio en USD (ej. `$1,450.00 USD`).
    - Muestra la conversión automática a moneda local según la tasa de cambio configurada.
- **Configurador de Tasa Dólar:**
  - Control de tasa de cambio dólar persistente en la cabecera / barra de control para ajustar la tasa de cambio del hospital en cualquier momento.

---

## 6. Selector de Compatibilidad Quirúrgica Avanzado
- Componente especializado en la ficha de producto y en el formulario:
  - **Barra de navegación por categorías**: Permite filtrar y explorar productos de otras familias (ej. explorar solo "Equipos de Poder" para ver qué consola o pieza de mano es compatible).
  - **Buscador interactivo por Nombre o SKU**: Reconoce inmediatamente si el usuario escribe el código SKU (ej. `BJ36006-V`) o parte del nombre (`Power console`).
  - **Chips de compatibilidad activa**: Muestra los productos seleccionados con su SKU, nombre y botón de desvincular.
  - **Campo para compatibilidad externa**: Permite anotar números de parte externos o especificaciones como `FOR BJ3602-B-90`.

---

## 7. Fases de Ejecución
1. **Tipos y Utilidades (`src/types.ts` y `src/utils/skuGenerator.ts`)**: Crear la lógica de prefijos e indexación numérica desde 1000, tipos de precio, tasa y compatibilidad.
2. **Actualización de Almacenamiento (`src/utils/storage.ts`)**: Migrar seed data con precios, tasa de cambio y enlaces de compatibilidad.
3. **Componente de Compatibilidad (`src/components/CompatibilitySelector.tsx`)**: Desarrollar el selector con categorías, buscador de SKU/nombre y badges.
4. **Módulo de Gestión de Categorías (`src/components/CategoryManager.tsx`)**: Crear la vista completa de renombrado, eliminación con reasignación y traslado de productos.
5. **Formulario de Producto (`src/components/ProductForm.tsx`)**: Integrar SKU automático, creación diferida de categorías, inputs de precio USD/tasa y selector de compatibilidad.
6. **Catálogo y Dashboard (`src/components/Dashboard.tsx`)**: Mostrar columna de precio USD/moneda local, badges de "No disponible para la venta", compatibilidad interactiva y enlace a gestión de categorías.
7. **Verificación y Pruebas**: Ejecutar `compile_applet` y `lint_applet` para garantizar cero errores y alta fluidez.
