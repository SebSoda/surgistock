import React, { useState, useMemo } from 'react';
import { Product, CategoryHierarchy, ViewMode, AppSettings } from '../types';
import {
  Plus,
  Search,
  Table as TableIcon,
  LayoutGrid,
  Download,
  RotateCcw,
  Package,
  ChevronRight,
  Copy,
  Check,
  FolderTree,
  DollarSign,
  Link2,
} from 'lucide-react';

interface DashboardProps {
  products: Product[];
  categories: CategoryHierarchy;
  settings: AppSettings;
  onNavigateToCreate: () => void;
  onNavigateToCategories: () => void;
  onUpdateStock: (productId: string, newStock: number) => void;
  onSelectProduct: (product: Product) => void;
  onResetSeedData: () => void;
  onExportCSV: () => void;
}

export const Dashboard: React.FC<DashboardProps> = ({
  products,
  categories,
  settings,
  onNavigateToCreate,
  onNavigateToCategories,
  onUpdateStock,
  onSelectProduct,
  onResetSeedData,
  onExportCSV,
}) => {
  const [searchTerm, setSearchTerm] = useState<string>('');
  const [categoryFilter, setCategoryFilter] = useState<string>('ALL');
  const [subcategoryFilter, setSubcategoryFilter] = useState<string>('ALL');
  const [stockStatusFilter, setStockStatusFilter] = useState<string>('ALL');
  const [saleStatusFilter, setSaleStatusFilter] = useState<string>('ALL');
  const [viewMode, setViewMode] = useState<ViewMode>('table');
  const [copiedSku, setCopiedSku] = useState<string | null>(null);

  // Copy SKU feedback
  const handleCopySku = (sku: string, e: React.MouseEvent) => {
    e.stopPropagation();
    navigator.clipboard.writeText(sku);
    setCopiedSku(sku);
    setTimeout(() => setCopiedSku(null), 1500);
  };

  // Metrics computation
  const metrics = useMemo(() => {
    const totalItems = products.length;
    const totalUnits = products.reduce((acc, p) => acc + p.stock, 0);
    const lowStockCount = products.filter((p) => p.stock === 1).length;
    const outOfStockCount = products.filter((p) => p.stock === 0).length;
    const forSaleCount = products.filter(
      (p) => p.priceUsd !== null && p.priceUsd !== undefined && p.priceUsd > 0
    ).length;
    const activeCategoriesCount = Object.keys(categories).length;

    return {
      totalItems,
      totalUnits,
      lowStockCount,
      outOfStockCount,
      forSaleCount,
      activeCategoriesCount,
    };
  }, [products, categories]);

  // Subcategories available based on categoryFilter
  const availableSubcategories = useMemo(() => {
    if (categoryFilter === 'ALL') {
      const subs = new Set<string>();
      Object.values(categories).forEach((arr) => arr.forEach((s) => subs.add(s)));
      return Array.from(subs);
    }
    return categories[categoryFilter] || [];
  }, [categories, categoryFilter]);

  // Filtered products list
  const filteredProducts = useMemo(() => {
    return products.filter((p) => {
      // Search term
      if (searchTerm.trim()) {
        const query = searchTerm.toLowerCase();
        const matchesSku = p.sku.toLowerCase().includes(query);
        const matchesName = p.name.toLowerCase().includes(query);
        const matchesNotes = (p.notes || '').toLowerCase().includes(query);
        if (!matchesSku && !matchesName && !matchesNotes) return false;
      }

      // Category
      if (categoryFilter !== 'ALL' && p.category !== categoryFilter) {
        return false;
      }

      // Subcategory
      if (subcategoryFilter !== 'ALL' && p.subcategory !== subcategoryFilter) {
        return false;
      }

      // Stock filter
      if (stockStatusFilter === 'LOW' && p.stock !== 1) return false;
      if (stockStatusFilter === 'OUT' && p.stock !== 0) return false;
      if (stockStatusFilter === 'AVAILABLE' && p.stock < 2) return false;

      // Sale status filter
      const isForSale = p.priceUsd !== null && p.priceUsd !== undefined && p.priceUsd > 0;
      if (saleStatusFilter === 'FOR_SALE' && !isForSale) return false;
      if (saleStatusFilter === 'NOT_FOR_SALE' && isForSale) return false;

      return true;
    });
  }, [products, searchTerm, categoryFilter, subcategoryFilter, stockStatusFilter, saleStatusFilter]);

  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-8 space-y-6">
      {/* Hero / Action Bar */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-2">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900">
            Inventario Quirúrgico Central
          </h1>
          <p className="text-sm text-slate-500 mt-0.5">
            Equipos de poder, instrumental estéril y fresas con SKU automatizado y control de precios USD.
          </p>
        </div>

        <div className="flex items-center gap-2.5">
          <button
            onClick={onNavigateToCategories}
            className="inline-flex items-center gap-2 px-3.5 py-2.5 text-xs font-semibold text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50 transition-colors shadow-2xs whitespace-nowrap"
          >
            <FolderTree className="w-4 h-4 text-cyan-700" />
            <span>Gestionar Categorías</span>
          </button>

          <button
            onClick={onNavigateToCreate}
            className="inline-flex items-center gap-2 px-4 py-2.5 text-xs font-semibold text-white bg-cyan-700 rounded-lg hover:bg-cyan-800 active:bg-cyan-900 shadow-2xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-600 focus-visible:ring-offset-2 whitespace-nowrap shrink-0"
          >
            <Plus className="w-4 h-4" />
            <span>Agregar Nuevo Producto</span>
          </button>
        </div>
      </div>

      {/* KPI Metric Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-3.5">
        <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 block">
            Referencias (SKUs)
          </span>
          <div className="flex items-baseline gap-2 mt-1.5">
            <span className="font-mono text-2xl font-bold text-slate-900 tabular-nums">
              {metrics.totalItems}
            </span>
            <span className="text-xs text-slate-500">modelos</span>
          </div>
        </div>

        <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 block">
            Stock Total Unidades
          </span>
          <div className="flex items-baseline gap-2 mt-1.5">
            <span className="font-mono text-2xl font-bold text-cyan-800 tabular-nums">
              {metrics.totalUnits}
            </span>
            <span className="text-xs text-slate-500">piezas</span>
          </div>
        </div>

        <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 block">
            Para Venta Directa
          </span>
          <div className="flex items-baseline gap-2 mt-1.5">
            <span className="font-mono text-2xl font-bold text-emerald-700 tabular-nums">
              {metrics.forSaleCount}
            </span>
            <span className="text-xs text-slate-500">con precio USD</span>
          </div>
        </div>

        <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 block">
            Categorías Activas
          </span>
          <div className="flex items-baseline gap-2 mt-1.5">
            <span className="font-mono text-2xl font-bold text-slate-900 tabular-nums">
              {metrics.activeCategoriesCount}
            </span>
            <span className="text-xs text-slate-500">familias</span>
          </div>
        </div>

        <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs col-span-2 lg:col-span-1">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500 block">
            Alertas de Stock
          </span>
          <div className="flex items-baseline gap-2 mt-1.5">
            <span
              className={`font-mono text-2xl font-bold tabular-nums ${
                metrics.outOfStockCount > 0
                  ? 'text-rose-600'
                  : metrics.lowStockCount > 0
                  ? 'text-amber-600'
                  : 'text-emerald-700'
              }`}
            >
              {metrics.lowStockCount + metrics.outOfStockCount}
            </span>
            <span className="text-xs text-slate-500">
              {metrics.outOfStockCount > 0
                ? `${metrics.outOfStockCount} agotados`
                : `${metrics.lowStockCount} por reponer`}
            </span>
          </div>
        </div>
      </div>

      {/* Control Filter Bar */}
      <div className="bg-white rounded-xl border border-slate-200 p-4 shadow-2xs space-y-3">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
          {/* Search Input */}
          <div className="relative flex-1 max-w-md">
            <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400">
              <Search className="w-4 h-4" />
            </div>
            <input
              type="text"
              value={searchTerm}
              onChange={(e) => setSearchTerm(e.target.value)}
              placeholder="Buscar por código SKU, nombre o notas..."
              className="w-full pl-9 pr-3.5 py-2 text-xs bg-slate-50 hover:bg-white focus:bg-white rounded-lg border border-slate-300 focus:outline-none focus:ring-2 focus:ring-cyan-600 transition-colors"
            />
            {searchTerm && (
              <button
                onClick={() => setSearchTerm('')}
                className="absolute inset-y-0 right-0 pr-3 flex items-center text-xs text-slate-400 hover:text-slate-600"
              >
                Limpiar
              </button>
            )}
          </div>

          {/* Action Tools & View Toggle */}
          <div className="flex items-center gap-2 self-end lg:self-auto shrink-0">
            {/* View switcher */}
            <div className="flex items-center bg-slate-100 rounded-lg p-1 border border-slate-200">
              <button
                onClick={() => setViewMode('table')}
                className={`p-1.5 rounded-md text-xs font-medium transition-colors ${
                  viewMode === 'table'
                    ? 'bg-white text-slate-900 shadow-2xs'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
                title="Vista Tabla Quirúrgica"
              >
                <TableIcon className="w-4 h-4" />
              </button>
              <button
                onClick={() => setViewMode('grid')}
                className={`p-1.5 rounded-md text-xs font-medium transition-colors ${
                  viewMode === 'grid'
                    ? 'bg-white text-slate-900 shadow-2xs'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
                title="Vista Cuadrícula / Tarjetas"
              >
                <LayoutGrid className="w-4 h-4" />
              </button>
            </div>

            {/* CSV export */}
            <button
              onClick={onExportCSV}
              className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50 transition-colors whitespace-nowrap"
              title="Descargar reporte en CSV con precios y compatibilidad"
            >
              <Download className="w-3.5 h-3.5 text-slate-500" />
              <span>Exportar CSV</span>
            </button>

            {/* Reset Seed Data */}
            <button
              onClick={() => {
                if (
                  window.confirm(
                    '¿Deseas restaurar el catálogo a los datos semilla iniciales de prueba?'
                  )
                ) {
                  onResetSeedData();
                }
              }}
              className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium text-slate-500 hover:text-slate-800 bg-white border border-slate-200 rounded-lg hover:bg-slate-50 transition-colors"
              title="Restaurar a los productos y categorías iniciales"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span className="hidden sm:inline">Restaurar Semilla</span>
            </button>
          </div>
        </div>

        {/* Dropdowns Filter Row */}
        <div className="grid grid-cols-1 sm:grid-cols-4 gap-3 pt-2 border-t border-slate-100">
          {/* Category Filter */}
          <div>
            <label className="block text-[11px] font-semibold text-slate-500 uppercase tracking-wider mb-1">
              Categoría
            </label>
            <select
              value={categoryFilter}
              onChange={(e) => {
                setCategoryFilter(e.target.value);
                setSubcategoryFilter('ALL');
              }}
              className="w-full text-xs py-2 px-2.5 bg-white border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-cyan-600 text-slate-800"
            >
              <option value="ALL">Todas ({products.length})</option>
              {Object.keys(categories).map((cat) => {
                const count = products.filter((p) => p.category === cat).length;
                return (
                  <option key={cat} value={cat}>
                    {cat} ({count})
                  </option>
                );
              })}
            </select>
          </div>

          {/* Subcategory Filter */}
          <div>
            <label className="block text-[11px] font-semibold text-slate-500 uppercase tracking-wider mb-1">
              Subcategoría
            </label>
            <select
              value={subcategoryFilter}
              onChange={(e) => setSubcategoryFilter(e.target.value)}
              className="w-full text-xs py-2 px-2.5 bg-white border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-cyan-600 text-slate-800"
            >
              <option value="ALL">Todas las Subcategorías</option>
              {availableSubcategories.map((sub) => {
                const count = products.filter(
                  (p) =>
                    p.subcategory === sub &&
                    (categoryFilter === 'ALL' || p.category === categoryFilter)
                ).length;
                return (
                  <option key={sub} value={sub}>
                    {sub} ({count})
                  </option>
                );
              })}
            </select>
          </div>

          {/* Stock Status Filter */}
          <div>
            <label className="block text-[11px] font-semibold text-slate-500 uppercase tracking-wider mb-1">
              Stock
            </label>
            <select
              value={stockStatusFilter}
              onChange={(e) => setStockStatusFilter(e.target.value)}
              className="w-full text-xs py-2 px-2.5 bg-white border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-cyan-600 text-slate-800"
            >
              <option value="ALL">Todos los Stocks</option>
              <option value="AVAILABLE">Disponible (2+)</option>
              <option value="LOW">Stock Bajo (1)</option>
              <option value="OUT">Sin Stock (0)</option>
            </select>
          </div>

          {/* Sale Status Filter */}
          <div>
            <label className="block text-[11px] font-semibold text-slate-500 uppercase tracking-wider mb-1">
              Disponibilidad Comercial
            </label>
            <select
              value={saleStatusFilter}
              onChange={(e) => setSaleStatusFilter(e.target.value)}
              className="w-full text-xs py-2 px-2.5 bg-white border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-cyan-600 text-slate-800"
            >
              <option value="ALL">Todos los Estados</option>
              <option value="FOR_SALE">Disponibles para venta</option>
              <option value="NOT_FOR_SALE">No disponibles (Sin precio)</option>
            </select>
          </div>
        </div>
      </div>

      {/* Main Catalog View (Table or Grid) */}
      {filteredProducts.length === 0 ? (
        <div className="bg-white rounded-xl border border-slate-200 p-12 text-center shadow-2xs">
          <div className="w-12 h-12 rounded-full bg-slate-100 text-slate-400 mx-auto flex items-center justify-center mb-3">
            <Package className="w-6 h-6" />
          </div>
          <h3 className="text-base font-semibold text-slate-900">
            No se encontraron productos quirúrgicos
          </h3>
          <p className="text-sm text-slate-500 max-w-md mx-auto mt-1 mb-5">
            Ningún ítem coincide con los criterios de búsqueda o filtros seleccionados.
          </p>
          <div className="flex items-center justify-center gap-3">
            <button
              onClick={() => {
                setSearchTerm('');
                setCategoryFilter('ALL');
                setSubcategoryFilter('ALL');
                setStockStatusFilter('ALL');
                setSaleStatusFilter('ALL');
              }}
              className="px-4 py-2 text-xs font-semibold text-slate-700 bg-slate-100 hover:bg-slate-200 rounded-lg transition-colors"
            >
              Restablecer Filtros
            </button>
            <button
              onClick={onNavigateToCreate}
              className="px-4 py-2 text-xs font-semibold text-white bg-cyan-700 hover:bg-cyan-800 rounded-lg transition-colors"
            >
              Registrar Nuevo Producto
            </button>
          </div>
        </div>
      ) : viewMode === 'table' ? (
        /* TABLE VIEW */
        <div className="bg-white rounded-xl border border-slate-200 shadow-2xs overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50/75 text-[11px] font-semibold text-slate-500 uppercase tracking-wider">
                  <th className="py-3 px-4">Código (SKU)</th>
                  <th className="py-3 px-4">Descripción Quirúrgica</th>
                  <th className="py-3 px-4">Categoría / Subcategoría</th>
                  <th className="py-3 px-4">Precio (USD / Local)</th>
                  <th className="py-3 px-4">Compatibilidad</th>
                  <th className="py-3 px-4 text-center">Stock</th>
                  <th className="py-3 px-4 text-right">Gestión</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 text-xs">
                {filteredProducts.map((p) => {
                  const isLow = p.stock === 1;
                  const isOut = p.stock === 0;
                  const isForSale = p.priceUsd !== null && p.priceUsd !== undefined && p.priceUsd > 0;
                  const localPrice = isForSale ? (p.priceUsd as number) * settings.usdExchangeRate : null;

                  return (
                    <tr
                      key={p.id}
                      onClick={() => onSelectProduct(p)}
                      className="hover:bg-slate-50/80 transition-colors cursor-pointer group"
                    >
                      {/* SKU */}
                      <td className="py-3 px-4 whitespace-nowrap">
                        <div className="flex items-center gap-1.5">
                          <span className="font-mono text-xs font-bold px-2 py-0.5 rounded bg-slate-100 text-slate-900 group-hover:bg-cyan-50 group-hover:text-cyan-900 transition-colors">
                            {p.sku}
                          </span>
                          <button
                            onClick={(e) => handleCopySku(p.sku, e)}
                            className="text-slate-400 hover:text-slate-600 p-1 rounded hover:bg-slate-200/50 transition-colors"
                            title="Copiar código SKU"
                          >
                            {copiedSku === p.sku ? (
                              <Check className="w-3.5 h-3.5 text-emerald-600" />
                            ) : (
                              <Copy className="w-3.5 h-3.5" />
                            )}
                          </button>
                        </div>
                      </td>

                      {/* Name */}
                      <td className="py-3 px-4 font-semibold text-slate-900 max-w-xs">
                        <div className="truncate">{p.name}</div>
                      </td>

                      {/* Category & Subcategory */}
                      <td className="py-3 px-4 whitespace-nowrap">
                        <div className="flex items-center gap-1.5 text-slate-600">
                          <span className="font-medium text-slate-800">{p.category}</span>
                          {p.subcategory && (
                            <>
                              <span className="text-slate-300">·</span>
                              <span className="text-slate-500">{p.subcategory}</span>
                            </>
                          )}
                        </div>
                      </td>

                      {/* Price & Sale Status */}
                      <td className="py-3 px-4 whitespace-nowrap">
                        {isForSale ? (
                          <div>
                            <span className="font-mono font-bold text-slate-900 tabular-nums">
                              ${(p.priceUsd as number).toFixed(2)} USD
                            </span>
                            <span className="block text-[11px] text-slate-400 font-mono">
                              ≈ {settings.currencySymbol} {(localPrice as number).toLocaleString(undefined, { minimumFractionDigits: 2 })}
                            </span>
                          </div>
                        ) : (
                          <div>
                            <span className="font-medium text-slate-600">No especificado</span>
                            <span className="block text-[10px] text-amber-700 font-medium">
                              No disponible para venta
                            </span>
                          </div>
                        )}
                      </td>

                      {/* Compatibility Indicator */}
                      <td className="py-3 px-4 whitespace-nowrap">
                        <div className="flex items-center gap-1.5">
                          {p.compatibleProductIds && p.compatibleProductIds.length > 0 ? (
                            <span className="inline-flex items-center gap-1 text-[11px] font-medium text-cyan-800 bg-cyan-50 px-2 py-0.5 rounded border border-cyan-100">
                              <Link2 className="w-3 h-3" />
                              {p.compatibleProductIds.length} compat.
                            </span>
                          ) : (
                            <span className="text-slate-300 text-[11px] italic">Sin vincular</span>
                          )}
                          {p.notes && (
                            <span
                              className="text-[10px] text-slate-400 max-w-[100px] truncate block font-mono"
                              title={p.notes}
                            >
                              {p.notes}
                            </span>
                          )}
                        </div>
                      </td>

                      {/* Stock Stepper */}
                      <td className="py-3 px-4 whitespace-nowrap">
                        <div
                          className="flex items-center justify-center gap-1.5"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <button
                            onClick={() => onUpdateStock(p.id, Math.max(0, p.stock - 1))}
                            disabled={p.stock <= 0}
                            className="w-6 h-6 rounded bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs font-bold disabled:opacity-30 disabled:cursor-not-allowed transition-colors flex items-center justify-center"
                            title="Descontar 1 unidad"
                          >
                            -
                          </button>

                          <div className="min-w-[3rem] text-center">
                            <span
                              className={`font-mono font-bold text-sm tabular-nums block ${
                                isOut
                                  ? 'text-rose-600'
                                  : isLow
                                  ? 'text-amber-700'
                                  : 'text-slate-900'
                              }`}
                            >
                              {p.stock}
                            </span>
                            <span className="text-[10px] text-slate-400 block -mt-0.5">
                              {isOut ? 'Agotado' : isLow ? 'Último' : 'Disponible'}
                            </span>
                          </div>

                          <button
                            onClick={() => onUpdateStock(p.id, p.stock + 1)}
                            className="w-6 h-6 rounded bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs font-bold transition-colors flex items-center justify-center"
                            title="Añadir 1 unidad"
                          >
                            +
                          </button>
                        </div>
                      </td>

                      {/* Actions */}
                      <td className="py-3 px-4 text-right whitespace-nowrap">
                        <button
                          onClick={() => onSelectProduct(p)}
                          className="inline-flex items-center gap-1 text-xs font-semibold text-cyan-700 hover:text-cyan-800 transition-colors p-1"
                        >
                          <span>Ficha</span>
                          <ChevronRight className="w-3.5 h-3.5" />
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        /* GRID VIEW */
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
          {filteredProducts.map((p) => {
            const isLow = p.stock === 1;
            const isOut = p.stock === 0;
            const isForSale = p.priceUsd !== null && p.priceUsd !== undefined && p.priceUsd > 0;
            const localPrice = isForSale ? (p.priceUsd as number) * settings.usdExchangeRate : null;

            return (
              <div
                key={p.id}
                onClick={() => onSelectProduct(p)}
                className="bg-white rounded-xl border border-slate-200 p-5 shadow-2xs hover:border-cyan-300 hover:shadow-xs transition-all cursor-pointer flex flex-col justify-between group"
              >
                <div>
                  <div className="flex items-start justify-between gap-2 mb-2">
                    <span className="font-mono text-xs font-bold px-2 py-0.5 rounded bg-slate-100 text-slate-900 group-hover:bg-cyan-50 group-hover:text-cyan-900">
                      {p.sku}
                    </span>
                    <span
                      className={`text-[11px] font-semibold ${
                        isOut
                          ? 'text-rose-600'
                          : isLow
                          ? 'text-amber-700'
                          : 'text-emerald-700'
                      }`}
                    >
                      {isOut ? 'Agotado' : isLow ? 'Stock Bajo (1)' : 'Disponible'}
                    </span>
                  </div>

                  <h3 className="text-base font-bold text-slate-900 group-hover:text-cyan-800 transition-colors">
                    {p.name}
                  </h3>

                  <div className="flex items-center gap-1.5 text-xs text-slate-500 mt-1">
                    <span className="font-medium text-slate-700">{p.category}</span>
                    {p.subcategory && (
                      <>
                        <span>·</span>
                        <span className="text-slate-500">{p.subcategory}</span>
                      </>
                    )}
                  </div>

                  {/* Pricing Badge */}
                  <div className="mt-3 p-2 rounded-lg bg-slate-50 border border-slate-100 flex items-center justify-between">
                    <span className="text-[11px] text-slate-500">Precio Venta:</span>
                    {isForSale ? (
                      <div className="text-right">
                        <span className="font-mono font-bold text-xs text-slate-900">
                          ${(p.priceUsd as number).toFixed(2)} USD
                        </span>
                        <span className="block text-[10px] text-slate-400 font-mono">
                          ≈ {settings.currencySymbol} {(localPrice as number).toLocaleString(undefined, { minimumFractionDigits: 2 })}
                        </span>
                      </div>
                    ) : (
                      <span className="text-[11px] font-medium text-amber-700">
                        No especificado (No venta)
                      </span>
                    )}
                  </div>

                  {/* Compatibility count */}
                  {p.compatibleProductIds && p.compatibleProductIds.length > 0 && (
                    <div className="mt-2 text-xs text-cyan-800 flex items-center gap-1">
                      <Link2 className="w-3.5 h-3.5" />
                      <span>{p.compatibleProductIds.length} equipos compatibles vinculados</span>
                    </div>
                  )}
                </div>

                <div className="flex items-center justify-between pt-4 mt-4 border-t border-slate-100">
                  <div className="flex items-center gap-1">
                    <span className="text-xs text-slate-500">Stock:</span>
                    <span className="font-mono font-bold text-base text-slate-900 tabular-nums">
                      {p.stock}
                    </span>
                  </div>

                  <div
                    className="flex items-center gap-1"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <button
                      onClick={() => onUpdateStock(p.id, Math.max(0, p.stock - 1))}
                      disabled={p.stock <= 0}
                      className="w-7 h-7 rounded bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs font-bold disabled:opacity-30 disabled:cursor-not-allowed"
                    >
                      -
                    </button>
                    <button
                      onClick={() => onUpdateStock(p.id, p.stock + 1)}
                      className="w-7 h-7 rounded bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs font-bold"
                    >
                      +
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
