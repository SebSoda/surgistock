import React, { useState } from 'react';
import { Product, AppSettings } from '../types';
import { X, Trash2, Check, FileText, DollarSign, Link2, ExternalLink } from 'lucide-react';

interface ProductDetailModalProps {
  product: Product | null;
  allProducts: Product[];
  settings: AppSettings;
  onClose: () => void;
  onUpdateStock: (productId: string, newStock: number) => void;
  onUpdateNotes: (productId: string, notes: string) => void;
  onDeleteProduct: (productId: string) => void;
  onSelectProductById: (productId: string) => void;
}

export const ProductDetailModal: React.FC<ProductDetailModalProps> = ({
  product,
  allProducts,
  settings,
  onClose,
  onUpdateStock,
  onUpdateNotes,
  onDeleteProduct,
  onSelectProductById,
}) => {
  if (!product) return null;

  const [currentStock, setCurrentStock] = useState<number>(product.stock);
  const [currentNotes, setCurrentNotes] = useState<string>(product.notes || '');
  const [isEditingNotes, setIsEditingNotes] = useState<boolean>(false);
  const [confirmDelete, setConfirmDelete] = useState<boolean>(false);

  const handleStockChange = (delta: number) => {
    const updated = Math.max(0, currentStock + delta);
    setCurrentStock(updated);
    onUpdateStock(product.id, updated);
  };

  const handleSaveNotes = () => {
    onUpdateNotes(product.id, currentNotes);
    setIsEditingNotes(false);
  };

  const hasPrice = product.priceUsd !== null && product.priceUsd !== undefined && product.priceUsd > 0;
  const localPrice = hasPrice ? (product.priceUsd as number) * settings.usdExchangeRate : null;

  // Compatible products resolution
  const compatibleItems = allProducts.filter((p) =>
    (product.compatibleProductIds || []).includes(p.id)
  );

  return (
    <div className="fixed inset-0 z-50 overflow-y-auto bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4">
      <div
        className="bg-white rounded-xl shadow-xl max-w-lg w-full border border-slate-200 overflow-hidden animate-fadeIn"
        role="dialog"
        aria-modal="true"
      >
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-100 bg-slate-50/50">
          <div className="flex items-center gap-2">
            <span className="font-mono text-xs font-semibold px-2.5 py-1 rounded bg-cyan-100 text-cyan-900">
              {product.sku}
            </span>
            <span className="text-xs text-slate-500 font-medium">Ficha Quirúrgica</span>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-600 rounded-lg p-1.5 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-400"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Content */}
        <div className="p-6 space-y-5 max-h-[75vh] overflow-y-auto">
          {/* Title & Hierarchy */}
          <div>
            <h2 className="text-xl font-bold text-slate-900 leading-snug">{product.name}</h2>
            <div className="flex items-center gap-2 text-xs text-slate-500 mt-1.5">
              <span className="font-semibold text-slate-700">{product.category}</span>
              {product.subcategory && (
                <>
                  <span>/</span>
                  <span className="text-slate-600">{product.subcategory}</span>
                </>
              )}
            </div>
          </div>

          {/* Pricing & Sale Availability Card */}
          <div className="p-4 rounded-lg bg-slate-50 border border-slate-200 space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs uppercase font-semibold tracking-wider text-slate-500 flex items-center gap-1.5">
                <DollarSign className="w-3.5 h-3.5 text-slate-400" />
                Precio y Disponibilidad Comercial
              </span>
              <span className="text-[11px] text-slate-400 font-mono">
                Tasa: {settings.usdExchangeRate.toFixed(2)} {settings.currencySymbol}/$
              </span>
            </div>

            {hasPrice ? (
              <div className="flex items-baseline justify-between pt-1">
                <div>
                  <span className="font-mono text-2xl font-bold text-slate-900 tabular-nums">
                    ${(product.priceUsd as number).toLocaleString(undefined, { minimumFractionDigits: 2 })} USD
                  </span>
                  <span className="text-xs text-emerald-700 font-medium ml-2">
                    ✓ Disponible para la venta
                  </span>
                </div>
                <div className="text-right">
                  <span className="text-xs font-mono text-slate-600 block">
                    ≈ {settings.currencySymbol}{' '}
                    {(localPrice as number).toLocaleString(undefined, {
                      minimumFractionDigits: 2,
                      maximumFractionDigits: 2,
                    })}
                  </span>
                </div>
              </div>
            ) : (
              <div className="pt-1">
                <div className="flex items-center gap-2">
                  <span className="font-semibold text-slate-800 text-sm">Precio: No especificado</span>
                  <span className="text-xs text-amber-700 font-medium bg-amber-50 px-2 py-0.5 rounded border border-amber-200">
                    No disponible para la venta
                  </span>
                </div>
                <p className="text-[11px] text-slate-400 mt-0.5">
                  Este equipo no cuenta con cotización asignada, por lo que su estado de venta permanece inactivo.
                </p>
              </div>
            )}
          </div>

          {/* Stock Section */}
          <div className="p-4 rounded-lg bg-slate-50 border border-slate-200 flex items-center justify-between">
            <div>
              <span className="text-xs uppercase font-semibold tracking-wider text-slate-500">
                Disponibilidad en Quirófano
              </span>
              <div className="flex items-center gap-2 mt-1">
                <span className="font-mono text-2xl font-bold text-slate-900 tabular-nums">
                  {currentStock}
                </span>
                <span className="text-xs font-medium text-slate-600">unidades disponibles</span>
              </div>
            </div>

            <div className="flex items-center gap-1.5">
              <button
                onClick={() => handleStockChange(-1)}
                disabled={currentStock <= 0}
                className="w-9 h-9 rounded-md bg-white border border-slate-300 text-slate-700 font-bold hover:bg-slate-100 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                title="Disminuir stock"
              >
                -
              </button>
              <button
                onClick={() => handleStockChange(1)}
                className="w-9 h-9 rounded-md bg-white border border-slate-300 text-slate-700 font-bold hover:bg-slate-100 transition-colors"
                title="Aumentar stock"
              >
                +
              </button>
            </div>
          </div>

          {/* Compatible Equipment List */}
          <div className="space-y-2">
            <label className="text-xs uppercase font-semibold tracking-wider text-slate-600 flex items-center gap-1.5">
              <Link2 className="w-3.5 h-3.5 text-cyan-700" />
              Equipos e Instrumental Compatibles ({compatibleItems.length})
            </label>

            {compatibleItems.length > 0 ? (
              <div className="divide-y divide-slate-100 border border-slate-200 rounded-lg overflow-hidden bg-slate-50/50">
                {compatibleItems.map((c) => (
                  <div
                    key={c.id}
                    className="p-2.5 flex items-center justify-between hover:bg-white transition-colors"
                  >
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-xs font-semibold px-2 py-0.5 rounded bg-cyan-50 text-cyan-900">
                        {c.sku}
                      </span>
                      <span className="text-xs font-medium text-slate-800">{c.name}</span>
                      <span className="text-[11px] text-slate-400">({c.category})</span>
                    </div>

                    <button
                      onClick={() => onSelectProductById(c.id)}
                      className="text-xs text-cyan-700 hover:text-cyan-900 font-medium inline-flex items-center gap-1 p-1"
                      title="Abrir ficha de este producto compatible"
                    >
                      <span>Ver Ficha</span>
                      <ExternalLink className="w-3 h-3" />
                    </button>
                  </div>
                ))}
              </div>
            ) : (
              <p className="text-xs text-slate-400 italic p-3 bg-slate-50 rounded-lg border border-slate-100">
                No hay productos del inventario vinculados como compatibles directamente.
              </p>
            )}
          </div>

          {/* Technical Notes / Compatibility */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-xs uppercase font-semibold tracking-wider text-slate-600 flex items-center gap-1.5">
                <FileText className="w-3.5 h-3.5 text-slate-400" />
                Notas Técnicas y Observaciones
              </label>
              {!isEditingNotes && (
                <button
                  onClick={() => setIsEditingNotes(true)}
                  className="text-xs text-cyan-700 hover:text-cyan-800 font-medium"
                >
                  Editar
                </button>
              )}
            </div>

            {isEditingNotes ? (
              <div className="space-y-2">
                <textarea
                  rows={3}
                  value={currentNotes}
                  onChange={(e) => setCurrentNotes(e.target.value)}
                  className="w-full text-xs p-2.5 rounded-lg border border-slate-300 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  placeholder="Escribe notas de compatibilidad o protocolo de esterilización..."
                />
                <div className="flex justify-end gap-2">
                  <button
                    onClick={() => {
                      setCurrentNotes(product.notes || '');
                      setIsEditingNotes(false);
                    }}
                    className="px-2.5 py-1 text-xs text-slate-600 hover:text-slate-800"
                  >
                    Cancelar
                  </button>
                  <button
                    onClick={handleSaveNotes}
                    className="px-3 py-1 text-xs font-semibold text-white bg-cyan-700 rounded-md hover:bg-cyan-800"
                  >
                    Guardar
                  </button>
                </div>
              </div>
            ) : (
              <div className="text-xs p-3 rounded-lg bg-slate-50 border border-slate-200 text-slate-700 leading-relaxed min-h-[4rem]">
                {product.notes || (
                  <span className="italic text-slate-400">Sin notas técnicas registradas.</span>
                )}
              </div>
            )}
          </div>
        </div>

        {/* Footer Actions */}
        <div className="px-6 py-4 bg-slate-50 border-t border-slate-100 flex items-center justify-between">
          {!confirmDelete ? (
            <button
              onClick={() => setConfirmDelete(true)}
              className="text-xs text-rose-600 hover:text-rose-700 font-medium flex items-center gap-1.5 py-1.5 px-2 rounded hover:bg-rose-50 transition-colors"
            >
              <Trash2 className="w-4 h-4" />
              <span>Eliminar del Inventario</span>
            </button>
          ) : (
            <div className="flex items-center gap-2">
              <span className="text-xs text-rose-700 font-medium">¿Confirmar baja?</span>
              <button
                onClick={() => {
                  onDeleteProduct(product.id);
                  onClose();
                }}
                className="text-xs px-2.5 py-1 bg-rose-600 text-white rounded font-medium hover:bg-rose-700"
              >
                Sí, eliminar
              </button>
              <button
                onClick={() => setConfirmDelete(false)}
                className="text-xs px-2 py-1 text-slate-500 hover:text-slate-700"
              >
                No
              </button>
            </div>
          )}

          <button
            onClick={onClose}
            className="px-4 py-2 text-xs font-semibold text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-100 transition-colors"
          >
            Cerrar Ficha
          </button>
        </div>
      </div>
    </div>
  );
};
