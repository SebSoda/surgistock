import React, { useState, useEffect } from 'react';
import { CategoryHierarchy, Product, AppSettings } from '../types';
import { generateAutomatedSku } from '../utils/skuGenerator';
import { CompatibilitySelector } from './CompatibilitySelector';
import {
  Check,
  X,
  PlusCircle,
  Package,
  Layers,
  Hash,
  AlertCircle,
  ArrowLeft,
  Sparkles,
  DollarSign,
  Lock,
  Unlock,
} from 'lucide-react';

interface ProductFormProps {
  categories: CategoryHierarchy;
  products: Product[];
  settings: AppSettings;
  onSubmit: (
    productData: Omit<Product, 'id' | 'createdAt'>,
    newCategoryToRegister?: string,
    newSubcategoryToRegister?: { category: string; subcategory: string }
  ) => void;
  onCancel: () => void;
}

const NEW_CATEGORY_VALUE = '__CREATE_NEW_CATEGORY__';
const NEW_SUBCATEGORY_VALUE = '__CREATE_NEW_SUBCATEGORY__';

export const ProductForm: React.FC<ProductFormProps> = ({
  categories,
  products,
  settings,
  onSubmit,
  onCancel,
}) => {
  // Category state (may be an existing one or a pending new name)
  const [selectedCategory, setSelectedCategory] = useState<string>('');
  const [isCreatingCategory, setIsCreatingCategory] = useState<boolean>(false);
  const [newCategoryName, setNewCategoryName] = useState<string>('');

  // Subcategory state (may be existing, none, or pending new name)
  const [selectedSubcategory, setSelectedSubcategory] = useState<string>('');
  const [isCreatingSubcategory, setIsCreatingSubcategory] = useState<boolean>(false);
  const [newSubcategoryName, setNewSubcategoryName] = useState<string>('');

  // SKU state
  const [sku, setSku] = useState<string>('');
  const [isManualSku, setIsManualSku] = useState<boolean>(false);

  // Other product fields
  const [name, setName] = useState<string>('');
  const [stock, setStock] = useState<number>(1);
  const [priceUsdInput, setPriceUsdInput] = useState<string>('');
  const [compatibleProductIds, setCompatibleProductIds] = useState<string[]>([]);
  const [customNotes, setCustomNotes] = useState<string>('');

  // Form validation errors
  const [formErrors, setFormErrors] = useState<Record<string, string>>({});

  // Active Category Name (either selected existing or pending draft)
  const effectiveCategory = isCreatingCategory ? newCategoryName.trim() : selectedCategory;
  // Active Subcategory Name
  const effectiveSubcategory = isCreatingSubcategory ? newSubcategoryName.trim() : selectedSubcategory;

  // Auto-generate SKU whenever category or subcategory changes (unless manual override is enabled)
  useEffect(() => {
    if (!isManualSku && effectiveCategory) {
      const generated = generateAutomatedSku(effectiveCategory, effectiveSubcategory, products);
      setSku(generated);
    }
  }, [effectiveCategory, effectiveSubcategory, isManualSku, products]);

  // Handle category select change
  const handleCategoryChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const val = e.target.value;
    if (val === NEW_CATEGORY_VALUE) {
      setIsCreatingCategory(true);
      setNewCategoryName('');
      setSelectedCategory('');
      setSelectedSubcategory('');
      setIsCreatingSubcategory(false);
    } else {
      setIsCreatingCategory(false);
      setSelectedCategory(val);
      setSelectedSubcategory('');
      setIsCreatingSubcategory(false);
    }
  };

  // Handle subcategory select change
  const handleSubcategoryChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const val = e.target.value;
    if (val === NEW_SUBCATEGORY_VALUE) {
      setIsCreatingSubcategory(true);
      setNewSubcategoryName('');
      setSelectedSubcategory('');
    } else {
      setIsCreatingSubcategory(false);
      setSelectedSubcategory(val);
    }
  };

  // Computed price values
  const parsedPrice = priceUsdInput.trim() === '' ? null : parseFloat(priceUsdInput);
  const isForSale = parsedPrice !== null && !isNaN(parsedPrice) && parsedPrice > 0;
  const localPrice = isForSale ? (parsedPrice as number) * settings.usdExchangeRate : null;

  // Submit Handler
  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const errors: Record<string, string> = {};

    let catToSave = selectedCategory;
    let subToSave = selectedSubcategory;
    let newCatToReg: string | undefined = undefined;
    let newSubToReg: { category: string; subcategory: string } | undefined = undefined;

    // Resolve category
    if (isCreatingCategory) {
      const trimmed = newCategoryName.trim();
      if (!trimmed) {
        errors.category = 'Ingresa el nombre de la nueva categoría o cancela.';
      } else {
        catToSave = trimmed;
        newCatToReg = trimmed;
      }
    } else if (!catToSave) {
      errors.category = 'Selecciona una categoría quirúrgica.';
    }

    // Resolve subcategory
    if (isCreatingSubcategory) {
      const trimmedSub = newSubcategoryName.trim();
      if (!trimmedSub) {
        errors.subcategory = 'Ingresa el nombre de la nueva subcategoría o cancela.';
      } else {
        subToSave = trimmedSub;
        if (catToSave) {
          newSubToReg = { category: catToSave, subcategory: trimmedSub };
        }
      }
    }

    if (!name.trim()) {
      errors.name = 'El nombre o descripción del producto es obligatorio.';
    }

    if (!sku.trim()) {
      errors.sku = 'El código SKU no puede estar vacío.';
    }

    if (stock < 0 || isNaN(stock)) {
      errors.stock = 'El stock no puede ser negativo.';
    }

    if (priceUsdInput.trim() !== '' && (isNaN(Number(priceUsdInput)) || Number(priceUsdInput) < 0)) {
      errors.price = 'El precio debe ser un número válido o dejarse en blanco.';
    }

    if (Object.keys(errors).length > 0) {
      setFormErrors(errors);
      return;
    }

    // Submit product with deferred category registration
    onSubmit(
      {
        sku: sku.trim().toUpperCase(),
        name: name.trim(),
        category: catToSave,
        subcategory: subToSave,
        stock: Math.floor(stock),
        priceUsd: isForSale ? (parsedPrice as number) : null,
        compatibleProductIds,
        notes: customNotes.trim(),
      },
      newCatToReg,
      newSubToReg
    );
  };

  const availableSubcategories = selectedCategory ? categories[selectedCategory] || [] : [];

  return (
    <div className="max-w-5xl mx-auto px-4 sm:px-6 lg:px-8 py-8 space-y-6">
      {/* Breadcrumb Navigation */}
      <div>
        <button
          onClick={onCancel}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 hover:text-cyan-700 transition-colors mb-2"
        >
          <ArrowLeft className="w-3.5 h-3.5" />
          <span>Volver al Catálogo</span>
        </button>
        <h1 className="text-2xl font-bold tracking-tight text-slate-900">
          Registrar Nuevo Producto Quirúrgico
        </h1>
        <p className="text-sm text-slate-500 mt-1">
          Formulario médico con SKU automatizado, estructura de costos y compatibilidad interactiva.
        </p>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-8">
        {/* Main Form (2 cols) */}
        <form onSubmit={handleSubmit} className="lg:col-span-2 space-y-6">
          {/* Card 1: Clasificación de Inventario */}
          <div className="bg-white rounded-xl border border-slate-200 p-6 shadow-2xs space-y-4">
            <div className="flex items-center gap-2 pb-3 border-b border-slate-100">
              <Layers className="w-5 h-5 text-cyan-700" />
              <div>
                <h2 className="text-base font-semibold text-slate-900">
                  Clasificación de Inventario
                </h2>
                <p className="text-xs text-slate-400">
                  Las nuevas categorías se formalizarán en el sistema una vez que guardes el producto.
                </p>
              </div>
            </div>

            {/* Categoría Principal */}
            <div>
              <label
                htmlFor="category-select"
                className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5"
              >
                Categoría Principal <span className="text-rose-500">*</span>
              </label>

              {!isCreatingCategory ? (
                <select
                  id="category-select"
                  value={selectedCategory}
                  onChange={handleCategoryChange}
                  className={`w-full rounded-lg border bg-white px-3.5 py-2.5 text-sm text-slate-800 transition-colors focus:outline-none focus:ring-2 focus:ring-cyan-600 ${
                    formErrors.category ? 'border-rose-300 bg-rose-50/30' : 'border-slate-300'
                  }`}
                >
                  <option value="">-- Seleccionar Categoría Quirúrgica --</option>
                  {Object.keys(categories).map((cat) => (
                    <option key={cat} value={cat}>
                      {cat}
                    </option>
                  ))}
                  <option disabled className="text-slate-400">
                    ──────────
                  </option>
                  <option
                    value={NEW_CATEGORY_VALUE}
                    className="font-semibold text-cyan-700 bg-cyan-50"
                  >
                    + Crear nueva categoría...
                  </option>
                </select>
              ) : (
                /* Inline draft category input */
                <div className="p-3.5 rounded-lg border border-cyan-300 bg-cyan-50/60 space-y-2 animate-fadeIn">
                  <div className="flex items-center justify-between text-xs font-semibold text-cyan-900">
                    <span className="flex items-center gap-1.5">
                      <PlusCircle className="w-4 h-4 text-cyan-700" />
                      Nueva Categoría (se guardará con el producto)
                    </span>
                    <button
                      type="button"
                      onClick={() => {
                        setIsCreatingCategory(false);
                        setNewCategoryName('');
                        setSelectedCategory('');
                      }}
                      className="text-slate-400 hover:text-slate-600 p-1"
                    >
                      <X className="w-4 h-4" />
                    </button>
                  </div>
                  <input
                    type="text"
                    autoFocus
                    value={newCategoryName}
                    onChange={(e) => {
                      setNewCategoryName(e.target.value);
                      setFormErrors((prev) => ({ ...prev, category: '' }));
                    }}
                    placeholder="Ej. Artroscopia y Fijación"
                    className="w-full rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  />
                  <p className="text-[11px] text-cyan-800">
                    Se asociará a este producto y se añadirá al árbol de categorías al completar el registro.
                  </p>
                </div>
              )}

              {formErrors.category && !isCreatingCategory && (
                <p className="text-xs text-rose-600 mt-1 flex items-center gap-1">
                  <AlertCircle className="w-3 h-3" />
                  {formErrors.category}
                </p>
              )}
            </div>

            {/* Subcategoría */}
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label
                  htmlFor="subcategory-select"
                  className="block text-xs font-semibold text-slate-700 uppercase tracking-wider"
                >
                  Subcategoría
                </label>
                {!effectiveCategory && (
                  <span className="text-xs text-slate-400 italic">
                    Selecciona una categoría primero
                  </span>
                )}
              </div>

              {!isCreatingSubcategory ? (
                <select
                  id="subcategory-select"
                  disabled={!effectiveCategory}
                  value={selectedSubcategory}
                  onChange={handleSubcategoryChange}
                  className={`w-full rounded-lg border bg-white px-3.5 py-2.5 text-sm text-slate-800 transition-colors focus:outline-none focus:ring-2 focus:ring-cyan-600 disabled:bg-slate-100 disabled:text-slate-400 disabled:cursor-not-allowed ${
                    formErrors.subcategory ? 'border-rose-300 bg-rose-50/30' : 'border-slate-300'
                  }`}
                >
                  <option value="">
                    {!effectiveCategory
                      ? '-- Requiere categoría primero --'
                      : '(Sin subcategoría - Anexar directamente a categoría principal)'}
                  </option>
                  {availableSubcategories.map((sub) => (
                    <option key={sub} value={sub}>
                      {sub}
                    </option>
                  ))}
                  {effectiveCategory && (
                    <>
                      <option disabled className="text-slate-400">
                        ──────────
                      </option>
                      <option
                        value={NEW_SUBCATEGORY_VALUE}
                        className="font-semibold text-cyan-700 bg-cyan-50"
                      >
                        + Crear nueva subcategoría en "{effectiveCategory}"...
                      </option>
                    </>
                  )}
                </select>
              ) : (
                /* Inline draft subcategory input */
                <div className="p-3.5 rounded-lg border border-cyan-300 bg-cyan-50/60 space-y-2 animate-fadeIn">
                  <div className="flex items-center justify-between text-xs font-semibold text-cyan-900">
                    <span className="flex items-center gap-1.5">
                      <PlusCircle className="w-4 h-4 text-cyan-700" />
                      Nueva Subcategoría en "{effectiveCategory}"
                    </span>
                    <button
                      type="button"
                      onClick={() => {
                        setIsCreatingSubcategory(false);
                        setNewSubcategoryName('');
                        setSelectedSubcategory('');
                      }}
                      className="text-slate-400 hover:text-slate-600 p-1"
                    >
                      <X className="w-4 h-4" />
                    </button>
                  </div>
                  <input
                    type="text"
                    autoFocus
                    value={newSubcategoryName}
                    onChange={(e) => {
                      setNewSubcategoryName(e.target.value);
                      setFormErrors((prev) => ({ ...prev, subcategory: '' }));
                    }}
                    placeholder="Ej. Brocas de Carburo"
                    className="w-full rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  />
                </div>
              )}

              {formErrors.subcategory && !isCreatingSubcategory && (
                <p className="text-xs text-rose-600 mt-1 flex items-center gap-1">
                  <AlertCircle className="w-3 h-3" />
                  {formErrors.subcategory}
                </p>
              )}
            </div>
          </div>

          {/* Card 2: Identificación y SKU Automatizado */}
          <div className="bg-white rounded-xl border border-slate-200 p-6 shadow-2xs space-y-4">
            <div className="flex items-center gap-2 pb-3 border-b border-slate-100">
              <Package className="w-5 h-5 text-cyan-700" />
              <h2 className="text-base font-semibold text-slate-900">
                Identificación y Código SKU
              </h2>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              {/* Automated SKU Field */}
              <div>
                <div className="flex items-center justify-between mb-1.5">
                  <label
                    htmlFor="sku-input"
                    className="block text-xs font-semibold text-slate-700 uppercase tracking-wider"
                  >
                    Código de Referencia (SKU) <span className="text-rose-500">*</span>
                  </label>
                  <button
                    type="button"
                    onClick={() => setIsManualSku(!isManualSku)}
                    className="text-[11px] text-cyan-700 hover:text-cyan-800 font-medium inline-flex items-center gap-1"
                  >
                    {isManualSku ? (
                      <>
                        <Unlock className="w-3 h-3 text-amber-600" />
                        <span>Manual</span>
                      </>
                    ) : (
                      <>
                        <Lock className="w-3 h-3 text-cyan-700" />
                        <span>Automático</span>
                      </>
                    )}
                  </button>
                </div>

                <div className="relative">
                  <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400">
                    <Hash className="w-4 h-4" />
                  </div>
                  <input
                    id="sku-input"
                    type="text"
                    readOnly={!isManualSku}
                    value={sku}
                    onChange={(e) => setSku(e.target.value.toUpperCase())}
                    placeholder="EP-CO-1000"
                    className={`w-full pl-9 pr-3.5 py-2.5 rounded-lg border font-mono text-sm tracking-wide transition-colors ${
                      !isManualSku
                        ? 'bg-slate-50 text-cyan-900 border-slate-200 font-bold'
                        : 'bg-white text-slate-900 border-cyan-400 focus:outline-none focus:ring-2 focus:ring-cyan-600'
                    }`}
                  />
                </div>
                <p className="text-[11px] text-slate-400 mt-1">
                  {!isManualSku
                    ? 'Generado por iniciales de categoría y correlativo desde 1000.'
                    : 'Modo manual activo: puedes asignar un código de fabricante específico.'}
                </p>
                {formErrors.sku && (
                  <p className="text-xs text-rose-600 mt-1 flex items-center gap-1">
                    <AlertCircle className="w-3 h-3" />
                    {formErrors.sku}
                  </p>
                )}
              </div>

              {/* Nombre / Descripción Base */}
              <div>
                <label
                  htmlFor="name-input"
                  className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5"
                >
                  Nombre / Descripción Base <span className="text-rose-500">*</span>
                </label>
                <input
                  id="name-input"
                  type="text"
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value);
                    setFormErrors((prev) => ({ ...prev, name: '' }));
                  }}
                  placeholder="Ej. Electric handpiece, Power console..."
                  className={`w-full px-3.5 py-2.5 rounded-lg border text-sm bg-white text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600 ${
                    formErrors.name ? 'border-rose-300 bg-rose-50/30' : 'border-slate-300'
                  }`}
                />
                {formErrors.name && (
                  <p className="text-xs text-rose-600 mt-1 flex items-center gap-1">
                    <AlertCircle className="w-3 h-3" />
                    {formErrors.name}
                  </p>
                )}
              </div>
            </div>

            {/* Stock & Costos / Tasa Dólar */}
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-2">
              {/* Stock */}
              <div>
                <label
                  htmlFor="stock-input"
                  className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5"
                >
                  Cantidad Inicial (Stock Físico) <span className="text-rose-500">*</span>
                </label>
                <div className="flex items-center rounded-lg border border-slate-300 bg-white overflow-hidden focus-within:ring-2 focus-within:ring-cyan-600">
                  <button
                    type="button"
                    onClick={() => setStock((prev) => Math.max(0, prev - 1))}
                    className="px-3.5 py-2.5 bg-slate-50 hover:bg-slate-100 text-slate-600 font-bold border-r border-slate-200"
                  >
                    -
                  </button>
                  <input
                    id="stock-input"
                    type="number"
                    min="0"
                    value={stock}
                    onChange={(e) => setStock(Math.max(0, parseInt(e.target.value, 10) || 0))}
                    className="w-full text-center py-2.5 font-mono tabular-nums text-sm font-semibold text-slate-900 focus:outline-none"
                  />
                  <button
                    type="button"
                    onClick={() => setStock((prev) => prev + 1)}
                    className="px-3.5 py-2.5 bg-slate-50 hover:bg-slate-100 text-slate-600 font-bold border-l border-slate-200"
                  >
                    +
                  </button>
                </div>
              </div>

              {/* Precio USD y Tasa Dólar */}
              <div>
                <div className="flex items-center justify-between mb-1.5">
                  <label
                    htmlFor="price-input"
                    className="block text-xs font-semibold text-slate-700 uppercase tracking-wider"
                  >
                    Precio de Venta (USD)
                  </label>
                  <span className="text-[11px] text-slate-400">
                    Tasa: {settings.usdExchangeRate.toFixed(2)} {settings.currencySymbol}/$
                  </span>
                </div>

                <div className="relative">
                  <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400">
                    <DollarSign className="w-4 h-4" />
                  </div>
                  <input
                    id="price-input"
                    type="number"
                    step="0.01"
                    min="0"
                    value={priceUsdInput}
                    onChange={(e) => setPriceUsdInput(e.target.value)}
                    placeholder="Dejar vacío si no se especifica"
                    className="w-full pl-9 pr-3.5 py-2.5 rounded-lg border border-slate-300 text-sm font-mono tabular-nums bg-white text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  />
                </div>

                {/* Status Indicator for Price */}
                <div className="mt-1.5 text-xs">
                  {isForSale ? (
                    <div className="text-emerald-700 font-medium flex items-center justify-between">
                      <span>✓ Disponible para venta (${(parsedPrice as number).toFixed(2)} USD)</span>
                      <span className="text-slate-500 font-mono">
                        ≈ {settings.currencySymbol} {(localPrice as number).toLocaleString(undefined, { minimumFractionDigits: 2 })}
                      </span>
                    </div>
                  ) : (
                    <div className="text-slate-500 italic bg-slate-50 px-2 py-1 rounded border border-slate-100">
                      Precio: <span className="font-semibold text-slate-700">No especificado</span> · <span className="text-amber-700">No disponible para la venta</span>
                    </div>
                  )}
                </div>
              </div>
            </div>
          </div>

          {/* Card 3: Compatibilidad Quirúrgica */}
          <div className="bg-white rounded-xl border border-slate-200 p-6 shadow-2xs">
            <CompatibilitySelector
              products={products}
              categories={categories}
              selectedProductIds={compatibleProductIds}
              onChangeSelectedIds={setCompatibleProductIds}
              customNotes={customNotes}
              onChangeCustomNotes={setCustomNotes}
            />
          </div>

          {/* Action buttons */}
          <div className="flex items-center justify-end gap-3 pt-2">
            <button
              type="button"
              onClick={onCancel}
              className="px-5 py-2.5 text-sm font-medium text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50"
            >
              Cancelar
            </button>
            <button
              type="submit"
              className="px-6 py-2.5 text-sm font-semibold text-white bg-cyan-700 rounded-lg hover:bg-cyan-800 active:bg-cyan-900 shadow-2xs flex items-center gap-2"
            >
              <Check className="w-4 h-4" />
              <span>Guardar Producto</span>
            </button>
          </div>
        </form>

        {/* Live Preview Column (1 col) */}
        <div className="space-y-4">
          <div className="bg-slate-100/80 rounded-xl p-4 border border-slate-200 sticky top-24">
            <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-slate-600 mb-3">
              <Sparkles className="w-4 h-4 text-cyan-700" />
              Vista Previa de la Ficha
            </div>

            <div className="bg-white rounded-lg border border-slate-200 p-5 shadow-2xs space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <span className="font-mono text-xs font-semibold text-cyan-800 bg-cyan-50 px-2 py-0.5 rounded">
                    {sku || 'EP-XX-1000'}
                  </span>
                  <h3 className="text-base font-bold text-slate-900 mt-1.5 leading-snug">
                    {name.trim() || 'Nombre del Instrumental'}
                  </h3>
                </div>
                <div className="text-right shrink-0">
                  <span className="block text-xs text-slate-400">Stock</span>
                  <span className="font-mono text-lg font-bold text-slate-900 tabular-nums">
                    {stock}
                  </span>
                </div>
              </div>

              {/* Breadcrumb Category */}
              <div className="text-xs text-slate-500 flex items-center gap-1.5 pt-2 border-t border-slate-100">
                <span className="font-medium text-slate-800">
                  {effectiveCategory || 'Categoría'}
                </span>
                {effectiveSubcategory && (
                  <>
                    <span className="text-slate-300">/</span>
                    <span className="text-slate-600">{effectiveSubcategory}</span>
                  </>
                )}
              </div>

              {/* Price / Sale Availability Preview */}
              <div className="pt-2 border-t border-slate-100">
                <span className="text-[11px] font-semibold text-slate-500 uppercase tracking-wider block">
                  Estado de Venta & Precio
                </span>
                {isForSale ? (
                  <div className="mt-1 flex items-baseline justify-between">
                    <span className="font-mono font-bold text-base text-slate-900 tabular-nums">
                      ${(parsedPrice as number).toFixed(2)} USD
                    </span>
                    <span className="text-xs text-slate-500 font-mono">
                      ≈ {settings.currencySymbol} {(localPrice as number).toLocaleString(undefined, { minimumFractionDigits: 2 })}
                    </span>
                  </div>
                ) : (
                  <div className="mt-1 flex items-center gap-1.5 text-xs text-slate-500">
                    <span className="font-semibold text-slate-700">No especificado</span>
                    <span className="text-slate-300">·</span>
                    <span className="text-amber-700 font-medium">No disponible para la venta</span>
                  </div>
                )}
              </div>

              {/* Compatibility Preview */}
              <div className="pt-2 border-t border-slate-100 text-xs">
                <span className="font-semibold text-slate-600 block mb-1">
                  Compatibilidad ({compatibleProductIds.length}):
                </span>
                {compatibleProductIds.length > 0 ? (
                  <div className="flex flex-wrap gap-1">
                    {compatibleProductIds.map((id) => {
                      const matched = products.find((p) => p.id === id);
                      return (
                        <span
                          key={id}
                          className="font-mono text-[10px] bg-slate-100 text-slate-700 px-1.5 py-0.5 rounded"
                        >
                          {matched ? matched.sku : id}
                        </span>
                      );
                    })}
                  </div>
                ) : (
                  <span className="text-slate-400 italic">Sin vincular</span>
                )}

                {customNotes.trim() && (
                  <p className="mt-2 text-[11px] text-slate-600 bg-slate-50 p-1.5 rounded">
                    <strong>Notas:</strong> {customNotes}
                  </p>
                )}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
