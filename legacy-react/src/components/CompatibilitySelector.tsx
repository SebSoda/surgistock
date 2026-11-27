import React, { useState, useMemo } from 'react';
import { Product, CategoryHierarchy } from '../types';
import { Search, Link2, X, Check, FolderTree, Info } from 'lucide-react';

interface CompatibilitySelectorProps {
  products: Product[];
  categories: CategoryHierarchy;
  selectedProductIds: string[];
  onChangeSelectedIds: (ids: string[]) => void;
  customNotes: string;
  onChangeCustomNotes: (notes: string) => void;
  excludeProductId?: string;
}

export const CompatibilitySelector: React.FC<CompatibilitySelectorProps> = ({
  products,
  categories,
  selectedProductIds,
  onChangeSelectedIds,
  customNotes,
  onChangeCustomNotes,
  excludeProductId,
}) => {
  const [categoryFilter, setCategoryFilter] = useState<string>('ALL');
  const [searchTerm, setSearchTerm] = useState<string>('');
  const [isOpenBrowser, setIsOpenBrowser] = useState<boolean>(false);

  // Available candidate products (excluding current product being edited)
  const availableCandidates = useMemo(() => {
    return products.filter((p) => p.id !== excludeProductId);
  }, [products, excludeProductId]);

  // Filtered candidate list for selection
  const filteredCandidates = useMemo(() => {
    return availableCandidates.filter((p) => {
      // Category filter
      if (categoryFilter !== 'ALL' && p.category !== categoryFilter) {
        return false;
      }

      // Search term by SKU or Name
      if (searchTerm.trim()) {
        const query = searchTerm.trim().toLowerCase();
        const matchSku = p.sku.toLowerCase().includes(query);
        const matchName = p.name.toLowerCase().includes(query);
        if (!matchSku && !matchName) return false;
      }

      return true;
    });
  }, [availableCandidates, categoryFilter, searchTerm]);

  // Selected products details
  const selectedProducts = useMemo(() => {
    return availableCandidates.filter((p) => selectedProductIds.includes(p.id));
  }, [availableCandidates, selectedProductIds]);

  const handleToggleProduct = (productId: string) => {
    if (selectedProductIds.includes(productId)) {
      onChangeSelectedIds(selectedProductIds.filter((id) => id !== productId));
    } else {
      onChangeSelectedIds([...selectedProductIds, productId]);
    }
  };

  const handleRemoveProduct = (productId: string) => {
    onChangeSelectedIds(selectedProductIds.filter((id) => id !== productId));
  };

  return (
    <div className="space-y-4">
      {/* Label and Section Title */}
      <div className="flex items-center justify-between">
        <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider flex items-center gap-2">
          <Link2 className="w-4 h-4 text-cyan-700" />
          <span>Compatibilidad Quirúrgica de Equipos e Instrumental</span>
        </label>
        <span className="text-xs text-slate-500">
          {selectedProductIds.length} {selectedProductIds.length === 1 ? 'producto vinculado' : 'productos vinculados'}
        </span>
      </div>

      {/* Selected Items Badges List */}
      {selectedProducts.length > 0 ? (
        <div className="flex flex-wrap gap-2 p-3 bg-slate-50 border border-slate-200 rounded-lg">
          {selectedProducts.map((p) => (
            <div
              key={p.id}
              className="inline-flex items-center gap-2 px-2.5 py-1.5 rounded-md bg-white border border-cyan-200 shadow-2xs text-xs"
            >
              <span className="font-mono font-semibold text-cyan-800 bg-cyan-50 px-1.5 py-0.5 rounded">
                {p.sku}
              </span>
              <span className="font-medium text-slate-800 max-w-[140px] truncate">{p.name}</span>
              <button
                type="button"
                onClick={() => handleRemoveProduct(p.id)}
                className="text-slate-400 hover:text-rose-600 p-0.5 rounded transition-colors"
                title="Desvincular compatibilidad"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
          ))}
        </div>
      ) : (
        <div className="text-xs text-slate-400 italic p-3 bg-slate-50/70 border border-dashed border-slate-200 rounded-lg flex items-center gap-2">
          <Info className="w-4 h-4 text-slate-400 shrink-0" />
          <span>No hay equipos vinculados aún. Usa el buscador o navega por categorías abajo.</span>
        </div>
      )}

      {/* Interactive Picker Container */}
      <div className="border border-slate-200 rounded-lg bg-white overflow-hidden shadow-2xs">
        {/* Search & Category Filter Header */}
        <div className="p-3 bg-slate-50 border-b border-slate-200 space-y-2.5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            {/* Category Dropdown Navigator */}
            <div className="relative">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-400">
                <FolderTree className="w-3.5 h-3.5" />
              </div>
              <select
                value={categoryFilter}
                onChange={(e) => setCategoryFilter(e.target.value)}
                className="w-full pl-8 pr-3 py-1.5 text-xs bg-white border border-slate-300 rounded-md text-slate-800 focus:outline-none focus:ring-1 focus:ring-cyan-600"
              >
                <option value="ALL">Navegar por: Todas las Categorías</option>
                {Object.keys(categories).map((cat) => (
                  <option key={cat} value={cat}>
                    {cat}
                  </option>
                ))}
              </select>
            </div>

            {/* SKU and Name Search Input */}
            <div className="relative">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-400">
                <Search className="w-3.5 h-3.5" />
              </div>
              <input
                type="text"
                value={searchTerm}
                onChange={(e) => setSearchTerm(e.target.value)}
                placeholder="Buscar por SKU (ej. EP-CO) o Nombre..."
                className="w-full pl-8 pr-7 py-1.5 text-xs bg-white border border-slate-300 rounded-md text-slate-800 focus:outline-none focus:ring-1 focus:ring-cyan-600"
              />
              {searchTerm && (
                <button
                  type="button"
                  onClick={() => setSearchTerm('')}
                  className="absolute inset-y-0 right-0 pr-2 flex items-center text-slate-400 hover:text-slate-600"
                >
                  <X className="w-3 h-3" />
                </button>
              )}
            </div>
          </div>
        </div>

        {/* Scrollable Products List for linking */}
        <div className="max-h-48 overflow-y-auto divide-y divide-slate-100 text-xs">
          {filteredCandidates.length === 0 ? (
            <div className="p-4 text-center text-slate-400">
              No se encontraron productos coincidentes en el inventario.
            </div>
          ) : (
            filteredCandidates.map((cand) => {
              const isSelected = selectedProductIds.includes(cand.id);

              return (
                <div
                  key={cand.id}
                  className={`flex items-center justify-between px-3 py-2 transition-colors ${
                    isSelected ? 'bg-cyan-50/50' : 'hover:bg-slate-50'
                  }`}
                >
                  <div className="flex items-center gap-2.5 min-w-0 pr-2">
                    <span className="font-mono text-xs font-semibold px-2 py-0.5 rounded bg-slate-100 text-slate-700 shrink-0">
                      {cand.sku}
                    </span>
                    <div className="min-w-0 truncate">
                      <span className="font-semibold text-slate-900 block truncate">{cand.name}</span>
                      <span className="text-[11px] text-slate-500">
                        {cand.category} {cand.subcategory ? `· ${cand.subcategory}` : ''}
                      </span>
                    </div>
                  </div>

                  <button
                    type="button"
                    onClick={() => handleToggleProduct(cand.id)}
                    className={`inline-flex items-center gap-1 px-2.5 py-1 rounded text-xs font-medium transition-colors shrink-0 ${
                      isSelected
                        ? 'bg-cyan-700 text-white'
                        : 'bg-slate-100 text-slate-700 hover:bg-slate-200'
                    }`}
                  >
                    {isSelected ? (
                      <>
                        <Check className="w-3 h-3" />
                        <span>Vinculado</span>
                      </>
                    ) : (
                      <>
                        <span>+ Vincular</span>
                      </>
                    )}
                  </button>
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* External / Specific Model Compatibility Notes */}
      <div>
        <label className="block text-[11px] font-semibold text-slate-600 uppercase tracking-wider mb-1">
          Notas Adicionales de Compatibilidad / Equipos Externos
        </label>
        <input
          type="text"
          value={customNotes}
          onChange={(e) => onChangeCustomNotes(e.target.value)}
          placeholder="Ej. FOR BJ3602-B-90, acople rápido universal, autoclave a 134°C"
          className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg bg-white text-slate-800 focus:outline-none focus:ring-1 focus:ring-cyan-600"
        />
        <p className="text-[11px] text-slate-400 mt-1">
          Útil para indicar números de parte externos o aditamentos de otros fabricantes.
        </p>
      </div>
    </div>
  );
};
