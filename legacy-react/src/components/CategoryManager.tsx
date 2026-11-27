import React, { useState, useMemo } from 'react';
import { CategoryHierarchy, Product } from '../types';
import {
  FolderTree,
  Plus,
  Edit2,
  Trash2,
  ArrowRightLeft,
  Check,
  X,
  AlertTriangle,
  Layers,
  ArrowLeft,
  Search,
  Package,
} from 'lucide-react';

interface CategoryManagerProps {
  categories: CategoryHierarchy;
  products: Product[];
  onRenameCategory: (oldName: string, newName: string) => void;
  onRenameSubcategory: (category: string, oldName: string, newName: string) => void;
  onCreateCategory: (categoryName: string) => void;
  onCreateSubcategory: (categoryName: string, subcategoryName: string) => void;
  onDeleteSubcategory: (
    categoryName: string,
    subcategoryName: string,
    destination: { action: 'attach_to_parent' | 'move_to_sub'; targetSubcategory?: string }
  ) => void;
  onDeleteCategory: (categoryName: string, targetCategoryForProducts?: string) => void;
  onMoveProduct: (productId: string, newCategory: string, newSubcategory: string) => void;
  onBackToDashboard: () => void;
}

export const CategoryManager: React.FC<CategoryManagerProps> = ({
  categories,
  products,
  onRenameCategory,
  onRenameSubcategory,
  onCreateCategory,
  onCreateSubcategory,
  onDeleteSubcategory,
  onDeleteCategory,
  onMoveProduct,
  onBackToDashboard,
}) => {
  // Tab state: 'tree' | 'move'
  const [activeTab, setActiveTab] = useState<'tree' | 'move'>('tree');

  // Search filter
  const [searchQuery, setSearchQuery] = useState<string>('');

  // Inline creation states
  const [isAddingCategory, setIsAddingCategory] = useState<boolean>(false);
  const [newCategoryInput, setNewCategoryInput] = useState<string>('');
  const [addingSubcatToCategory, setAddingSubcatToCategory] = useState<string | null>(null);
  const [newSubcategoryInput, setNewSubcategoryInput] = useState<string>('');

  // Editing states
  const [editingCategory, setEditingCategory] = useState<string | null>(null);
  const [editingCategoryName, setEditingCategoryName] = useState<string>('');
  const [editingSubcategory, setEditingSubcategory] = useState<{ category: string; subcategory: string } | null>(null);
  const [editingSubcategoryName, setEditingSubcategoryName] = useState<string>('');

  // Delete Subcategory Modal state
  const [subcatToDelete, setSubcatToDelete] = useState<{ category: string; subcategory: string } | null>(null);
  const [subcatDeleteAction, setSubcatDeleteAction] = useState<'attach_to_parent' | 'move_to_sub'>('attach_to_parent');
  const [targetSubcategoryForDelete, setTargetSubcategoryForDelete] = useState<string>('');

  // Delete Category Modal state
  const [catToDelete, setCatToDelete] = useState<string | null>(null);
  const [targetCatForDelete, setTargetCatForDelete] = useState<string>('');

  // Product Move state
  const [selectedProductIdToMove, setSelectedProductIdToMove] = useState<string>('');
  const [moveToCategory, setMoveToCategory] = useState<string>('');
  const [moveToSubcategory, setMoveToSubcategory] = useState<string>('');

  // Count products by Category
  const getProductCountByCategory = (cat: string) => {
    return products.filter((p) => p.category === cat).length;
  };

  // Count products by Subcategory
  const getProductCountBySubcategory = (cat: string, sub: string) => {
    return products.filter((p) => p.category === cat && p.subcategory === sub).length;
  };

  // Count products attached directly to category (without subcategory)
  const getDirectProductCount = (cat: string) => {
    return products.filter((p) => p.category === cat && (!p.subcategory || p.subcategory.trim() === '')).length;
  };

  // Confirm rename category
  const handleSaveCategoryRename = (oldName: string) => {
    const trimmed = editingCategoryName.trim();
    if (trimmed && trimmed !== oldName) {
      onRenameCategory(oldName, trimmed);
    }
    setEditingCategory(null);
    setEditingCategoryName('');
  };

  // Confirm rename subcategory
  const handleSaveSubcategoryRename = (category: string, oldName: string) => {
    const trimmed = editingSubcategoryName.trim();
    if (trimmed && trimmed !== oldName) {
      onRenameSubcategory(category, oldName, trimmed);
    }
    setEditingSubcategory(null);
    setEditingSubcategoryName('');
  };

  // Create new Category
  const handleConfirmAddCategory = () => {
    const trimmed = newCategoryInput.trim();
    if (trimmed) {
      onCreateCategory(trimmed);
      setNewCategoryInput('');
      setIsAddingCategory(false);
    }
  };

  // Create new Subcategory
  const handleConfirmAddSubcategory = (cat: string) => {
    const trimmed = newSubcategoryInput.trim();
    if (trimmed) {
      onCreateSubcategory(cat, trimmed);
      setNewSubcategoryInput('');
      setAddingSubcatToCategory(null);
    }
  };

  // Handle Delete Subcategory confirmation
  const handleConfirmDeleteSubcategory = () => {
    if (!subcatToDelete) return;
    onDeleteSubcategory(subcatToDelete.category, subcatToDelete.subcategory, {
      action: subcatDeleteAction,
      targetSubcategory: targetSubcategoryForDelete,
    });
    setSubcatToDelete(null);
    setSubcatDeleteAction('attach_to_parent');
    setTargetSubcategoryForDelete('');
  };

  // Handle Delete Category confirmation
  const handleConfirmDeleteCategory = () => {
    if (!catToDelete) return;
    onDeleteCategory(catToDelete, targetCatForDelete || undefined);
    setCatToDelete(null);
    setTargetCatForDelete('');
  };

  // Handle move product
  const handleExecuteMoveProduct = (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedProductIdToMove || !moveToCategory) return;
    onMoveProduct(selectedProductIdToMove, moveToCategory, moveToSubcategory);
    setSelectedProductIdToMove('');
    setMoveToCategory('');
    setMoveToSubcategory('');
  };

  return (
    <div className="max-w-6xl mx-auto px-4 sm:px-6 lg:px-8 py-8 space-y-6">
      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-2">
        <div>
          <button
            onClick={onBackToDashboard}
            className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 hover:text-cyan-700 transition-colors mb-2"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
            <span>Volver al Catálogo</span>
          </button>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900 flex items-center gap-2">
            <FolderTree className="w-6 h-6 text-cyan-700" />
            Gestión y Clasificación de Categorías
          </h1>
          <p className="text-sm text-slate-500 mt-0.5">
            Organiza las familias de instrumental, renombra niveles y gestiona la reasignación de productos.
          </p>
        </div>

        {/* Tab switch */}
        <div className="flex items-center gap-2">
          <div className="flex bg-slate-100 p-1 rounded-lg border border-slate-200">
            <button
              onClick={() => setActiveTab('tree')}
              className={`px-3 py-1.5 text-xs font-semibold rounded-md transition-colors ${
                activeTab === 'tree' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              Árbol de Categorías
            </button>
            <button
              onClick={() => setActiveTab('move')}
              className={`px-3 py-1.5 text-xs font-semibold rounded-md transition-colors ${
                activeTab === 'move' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              Mover Productos de Categoría
            </button>
          </div>
        </div>
      </div>

      {activeTab === 'tree' ? (
        /* ÁRBOL DE CATEGORÍAS */
        <div className="space-y-6">
          {/* Action bar: Add category + search */}
          <div className="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-3 bg-white p-4 rounded-xl border border-slate-200 shadow-2xs">
            <div className="relative flex-1 max-w-sm">
              <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400">
                <Search className="w-4 h-4" />
              </div>
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="Filtrar categorías o subcategorías..."
                className="w-full pl-9 pr-3.5 py-1.5 text-xs bg-slate-50 border border-slate-300 rounded-lg text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
              />
            </div>

            <button
              onClick={() => setIsAddingCategory(true)}
              className="inline-flex items-center justify-center gap-1.5 px-3.5 py-2 text-xs font-semibold text-white bg-cyan-700 rounded-lg hover:bg-cyan-800 transition-colors shadow-2xs"
            >
              <Plus className="w-4 h-4" />
              <span>Nueva Categoría Principal</span>
            </button>
          </div>

          {/* New Category Box */}
          {isAddingCategory && (
            <div className="p-4 rounded-xl border border-cyan-300 bg-cyan-50/60 flex items-center gap-3 animate-fadeIn">
              <span className="text-xs font-semibold text-cyan-900 whitespace-nowrap">
                Nombre de la Categoría:
              </span>
              <input
                type="text"
                autoFocus
                value={newCategoryInput}
                onChange={(e) => setNewCategoryInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') handleConfirmAddCategory();
                  if (e.key === 'Escape') setIsAddingCategory(false);
                }}
                placeholder="Ej. Implantes Maxilofaciales"
                className="flex-1 text-xs px-3 py-2 bg-white border border-slate-300 rounded-lg focus:outline-none focus:ring-2 focus:ring-cyan-600"
              />
              <button
                onClick={handleConfirmAddCategory}
                className="px-3 py-2 bg-cyan-700 text-white rounded-lg text-xs font-semibold hover:bg-cyan-800"
              >
                Crear
              </button>
              <button
                onClick={() => {
                  setIsAddingCategory(false);
                  setNewCategoryInput('');
                }}
                className="px-3 py-2 bg-white text-slate-600 border border-slate-300 rounded-lg text-xs hover:bg-slate-50"
              >
                Cancelar
              </button>
            </div>
          )}

          {/* Categories Grid */}
          <div className="space-y-4">
            {Object.keys(categories)
              .filter((cat) => {
                if (!searchQuery.trim()) return true;
                const q = searchQuery.toLowerCase();
                const matchCat = cat.toLowerCase().includes(q);
                const matchSub = (categories[cat] || []).some((s) => s.toLowerCase().includes(q));
                return matchCat || matchSub;
              })
              .map((cat) => {
                const totalCatProducts = getProductCountByCategory(cat);
                const directCount = getDirectProductCount(cat);
                const subcategories = categories[cat] || [];

                return (
                  <div
                    key={cat}
                    className="bg-white rounded-xl border border-slate-200 shadow-2xs overflow-hidden"
                  >
                    {/* Category Header Row */}
                    <div className="p-4 bg-slate-50/80 border-b border-slate-200 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                      <div className="flex items-center gap-3">
                        <div className="w-8 h-8 rounded-lg bg-cyan-100 text-cyan-800 flex items-center justify-center font-bold text-xs">
                          {cat.slice(0, 2).toUpperCase()}
                        </div>

                        {editingCategory === cat ? (
                          <div className="flex items-center gap-2">
                            <input
                              type="text"
                              autoFocus
                              value={editingCategoryName}
                              onChange={(e) => setEditingCategoryName(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') handleSaveCategoryRename(cat);
                                if (e.key === 'Escape') setEditingCategory(null);
                              }}
                              className="text-sm font-bold text-slate-900 px-2 py-1 border border-cyan-400 rounded bg-white"
                            />
                            <button
                              onClick={() => handleSaveCategoryRename(cat)}
                              className="p-1 text-cyan-700 hover:text-cyan-900"
                              title="Guardar cambio"
                            >
                              <Check className="w-4 h-4" />
                            </button>
                            <button
                              onClick={() => setEditingCategory(null)}
                              className="p-1 text-slate-400 hover:text-slate-600"
                              title="Cancelar"
                            >
                              <X className="w-4 h-4" />
                            </button>
                          </div>
                        ) : (
                          <div>
                            <h2 className="text-base font-bold text-slate-900">{cat}</h2>
                            <span className="text-xs text-slate-500">
                              {totalCatProducts} {totalCatProducts === 1 ? 'producto' : 'productos'} en inventario
                              {directCount > 0 && ` (${directCount} anexados directamente)`}
                            </span>
                          </div>
                        )}
                      </div>

                      {/* Category Actions */}
                      <div className="flex items-center gap-2 self-end sm:self-auto">
                        <button
                          onClick={() => {
                            setAddingSubcatToCategory(cat);
                            setNewSubcategoryInput('');
                          }}
                          className="inline-flex items-center gap-1 px-2.5 py-1.5 text-xs font-semibold text-cyan-800 bg-cyan-50 hover:bg-cyan-100 border border-cyan-200 rounded-md transition-colors"
                        >
                          <Plus className="w-3.5 h-3.5" />
                          <span>Añadir Subcategoría</span>
                        </button>

                        <button
                          onClick={() => {
                            setEditingCategory(cat);
                            setEditingCategoryName(cat);
                          }}
                          className="p-1.5 text-slate-500 hover:text-slate-800 hover:bg-slate-200/60 rounded-md transition-colors"
                          title="Renombrar categoría"
                        >
                          <Edit2 className="w-4 h-4" />
                        </button>

                        <button
                          onClick={() => {
                            setCatToDelete(cat);
                            const otherCats = Object.keys(categories).filter((c) => c !== cat);
                            setTargetCatForDelete(otherCats[0] || '');
                          }}
                          className="p-1.5 text-slate-400 hover:text-rose-600 hover:bg-rose-50 rounded-md transition-colors"
                          title="Eliminar categoría"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    </div>

                    {/* Inline Subcategory Add Input */}
                    {addingSubcatToCategory === cat && (
                      <div className="p-3 bg-cyan-50/40 border-b border-cyan-100 flex items-center gap-2 animate-fadeIn">
                        <span className="text-xs font-semibold text-cyan-900">
                          Nueva Subcategoría en {cat}:
                        </span>
                        <input
                          type="text"
                          autoFocus
                          value={newSubcategoryInput}
                          onChange={(e) => setNewSubcategoryInput(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') handleConfirmAddSubcategory(cat);
                            if (e.key === 'Escape') setAddingSubcatToCategory(null);
                          }}
                          placeholder="Ej. Aditamentos Especiales"
                          className="flex-1 text-xs px-2.5 py-1.5 bg-white border border-slate-300 rounded-md"
                        />
                        <button
                          onClick={() => handleConfirmAddSubcategory(cat)}
                          className="px-2.5 py-1.5 bg-cyan-700 text-white text-xs font-semibold rounded-md"
                        >
                          Guardar
                        </button>
                        <button
                          onClick={() => setAddingSubcatToCategory(null)}
                          className="px-2.5 py-1.5 bg-white text-slate-600 border border-slate-300 text-xs rounded-md"
                        >
                          Cancelar
                        </button>
                      </div>
                    )}

                    {/* Subcategories List */}
                    <div className="p-4 space-y-2">
                      {subcategories.length === 0 ? (
                        <p className="text-xs text-slate-400 italic">
                          No hay subcategorías definidas. Los productos de esta categoría se anexan directamente al nivel principal.
                        </p>
                      ) : (
                        <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-3">
                          {subcategories.map((sub) => {
                            const count = getProductCountBySubcategory(cat, sub);
                            const isEditing =
                              editingSubcategory?.category === cat &&
                              editingSubcategory?.subcategory === sub;

                            return (
                              <div
                                key={sub}
                                className="p-3 rounded-lg border border-slate-200 bg-white hover:border-slate-300 transition-all flex items-center justify-between gap-2 shadow-2xs"
                              >
                                {isEditing ? (
                                  <div className="flex items-center gap-1.5 flex-1">
                                    <input
                                      type="text"
                                      autoFocus
                                      value={editingSubcategoryName}
                                      onChange={(e) => setEditingSubcategoryName(e.target.value)}
                                      onKeyDown={(e) => {
                                        if (e.key === 'Enter') handleSaveSubcategoryRename(cat, sub);
                                        if (e.key === 'Escape') setEditingSubcategory(null);
                                      }}
                                      className="text-xs font-semibold px-2 py-1 border border-cyan-400 rounded bg-white w-full"
                                    />
                                    <button
                                      onClick={() => handleSaveSubcategoryRename(cat, sub)}
                                      className="text-cyan-700 hover:text-cyan-900 p-1"
                                    >
                                      <Check className="w-3.5 h-3.5" />
                                    </button>
                                    <button
                                      onClick={() => setEditingSubcategory(null)}
                                      className="text-slate-400 hover:text-slate-600 p-1"
                                    >
                                      <X className="w-3.5 h-3.5" />
                                    </button>
                                  </div>
                                ) : (
                                  <>
                                    <div className="min-w-0">
                                      <span className="text-xs font-semibold text-slate-800 block truncate">
                                        {sub}
                                      </span>
                                      <span className="text-[11px] text-slate-500">
                                        {count} {count === 1 ? 'producto' : 'productos'}
                                      </span>
                                    </div>

                                    <div className="flex items-center gap-1 shrink-0">
                                      <button
                                        onClick={() => {
                                          setEditingSubcategory({ category: cat, subcategory: sub });
                                          setEditingSubcategoryName(sub);
                                        }}
                                        className="text-slate-400 hover:text-slate-700 p-1 rounded"
                                        title="Renombrar subcategoría"
                                      >
                                        <Edit2 className="w-3.5 h-3.5" />
                                      </button>
                                      <button
                                        onClick={() => {
                                          setSubcatToDelete({ category: cat, subcategory: sub });
                                          const otherSubs = subcategories.filter((s) => s !== sub);
                                          setTargetSubcategoryForDelete(otherSubs[0] || '');
                                        }}
                                        className="text-slate-400 hover:text-rose-600 p-1 rounded"
                                        title="Eliminar subcategoría con reasignación"
                                      >
                                        <Trash2 className="w-3.5 h-3.5" />
                                      </button>
                                    </div>
                                  </>
                                )}
                              </div>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
          </div>
        </div>
      ) : (
        /* PANTALLA MOVER PRODUCTOS DE CATEGORÍA */
        <div className="bg-white rounded-xl border border-slate-200 p-6 shadow-2xs space-y-6">
          <div className="flex items-center gap-2 pb-3 border-b border-slate-100">
            <ArrowRightLeft className="w-5 h-5 text-cyan-700" />
            <div>
              <h2 className="text-base font-bold text-slate-900">
                Traslado y Reasignación de Productos entre Categorías
              </h2>
              <p className="text-xs text-slate-500">
                Selecciona cualquier producto del catálogo y muévelo fácilmente a otra categoría o subcategoría.
              </p>
            </div>
          </div>

          <form onSubmit={handleExecuteMoveProduct} className="space-y-5 max-w-xl">
            {/* Step 1: Select Product */}
            <div>
              <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5">
                1. Seleccionar Producto a Mover
              </label>
              <select
                value={selectedProductIdToMove}
                onChange={(e) => {
                  const prodId = e.target.value;
                  setSelectedProductIdToMove(prodId);
                  const prod = products.find((p) => p.id === prodId);
                  if (prod) {
                    setMoveToCategory(prod.category);
                    setMoveToSubcategory(prod.subcategory || '');
                  }
                }}
                className="w-full text-xs py-2.5 px-3 bg-white border border-slate-300 rounded-lg text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
              >
                <option value="">-- Selecciona un producto del catálogo --</option>
                {products.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.sku} · {p.name} (Actual: {p.category} {p.subcategory ? `> ${p.subcategory}` : ''})
                  </option>
                ))}
              </select>
            </div>

            {selectedProductIdToMove && (
              <>
                {/* Step 2: Destination Category */}
                <div>
                  <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5">
                    2. Nueva Categoría Principal
                  </label>
                  <select
                    value={moveToCategory}
                    onChange={(e) => {
                      setMoveToCategory(e.target.value);
                      setMoveToSubcategory('');
                    }}
                    className="w-full text-xs py-2.5 px-3 bg-white border border-slate-300 rounded-lg text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  >
                    <option value="">-- Selecciona categoría de destino --</option>
                    {Object.keys(categories).map((cat) => (
                      <option key={cat} value={cat}>
                        {cat}
                      </option>
                    ))}
                  </select>
                </div>

                {/* Step 3: Destination Subcategory */}
                <div>
                  <label className="block text-xs font-semibold text-slate-700 uppercase tracking-wider mb-1.5">
                    3. Subcategoría de Destino
                  </label>
                  <select
                    value={moveToSubcategory}
                    onChange={(e) => setMoveToSubcategory(e.target.value)}
                    className="w-full text-xs py-2.5 px-3 bg-white border border-slate-300 rounded-lg text-slate-800 focus:outline-none focus:ring-2 focus:ring-cyan-600"
                  >
                    <option value="">
                      (Sin subcategoría - Anexar directamente a "{moveToCategory}")
                    </option>
                    {(categories[moveToCategory] || []).map((sub) => (
                      <option key={sub} value={sub}>
                        {sub}
                      </option>
                    ))}
                  </select>
                  <p className="text-[11px] text-slate-400 mt-1">
                    Puedes dejarla vacía para que el producto pertenezca directamente a la categoría principal.
                  </p>
                </div>

                <div className="pt-2">
                  <button
                    type="submit"
                    className="inline-flex items-center gap-2 px-5 py-2.5 text-xs font-semibold text-white bg-cyan-700 rounded-lg hover:bg-cyan-800 transition-colors shadow-2xs"
                  >
                    <Check className="w-4 h-4" />
                    <span>Confirmar Traslado de Producto</span>
                  </button>
                </div>
              </>
            )}
          </form>
        </div>
      )}

      {/* MODAL: Eliminar Subcategoría con Reasignación de Productos */}
      {subcatToDelete && (
        <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-xl max-w-md w-full p-6 shadow-xl border border-slate-200 space-y-4">
            <div className="flex items-center gap-2 text-amber-600">
              <AlertTriangle className="w-5 h-5 shrink-0" />
              <h3 className="text-base font-bold text-slate-900">
                Eliminar Subcategoría "{subcatToDelete.subcategory}"
              </h3>
            </div>

            <p className="text-xs text-slate-600 leading-relaxed">
              Hay{' '}
              <strong className="text-slate-900">
                {getProductCountBySubcategory(subcatToDelete.category, subcatToDelete.subcategory)} productos
              </strong>{' '}
              vinculados a esta subcategoría en "{subcatToDelete.category}". Para eliminarse, define dónde reubicarlos:
            </p>

            <div className="space-y-3 bg-slate-50 p-3 rounded-lg border border-slate-200 text-xs">
              <label className="flex items-start gap-2.5 cursor-pointer">
                <input
                  type="radio"
                  name="subcatAction"
                  checked={subcatDeleteAction === 'attach_to_parent'}
                  onChange={() => setSubcatDeleteAction('attach_to_parent')}
                  className="mt-0.5 text-cyan-600"
                />
                <div>
                  <span className="font-semibold text-slate-900 block">
                    Anexar directamente a la categoría principal
                  </span>
                  <span className="text-slate-500">
                    Los productos pertenecerán a "{subcatToDelete.category}" sin subcategoría.
                  </span>
                </div>
              </label>

              {(categories[subcatToDelete.category] || []).filter(
                (s) => s !== subcatToDelete.subcategory
              ).length > 0 && (
                <label className="flex items-start gap-2.5 cursor-pointer">
                  <input
                    type="radio"
                    name="subcatAction"
                    checked={subcatDeleteAction === 'move_to_sub'}
                    onChange={() => setSubcatDeleteAction('move_to_sub')}
                    className="mt-0.5 text-cyan-600"
                  />
                  <div className="flex-1">
                    <span className="font-semibold text-slate-900 block">
                      Mover productos a otra subcategoría
                    </span>
                    {subcatDeleteAction === 'move_to_sub' && (
                      <select
                        value={targetSubcategoryForDelete}
                        onChange={(e) => setTargetSubcategoryForDelete(e.target.value)}
                        className="mt-1.5 w-full text-xs p-1.5 bg-white border border-slate-300 rounded"
                      >
                        {(categories[subcatToDelete.category] || [])
                          .filter((s) => s !== subcatToDelete.subcategory)
                          .map((s) => (
                            <option key={s} value={s}>
                              {s}
                            </option>
                          ))}
                      </select>
                    )}
                  </div>
                </label>
              )}
            </div>

            <div className="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setSubcatToDelete(null)}
                className="px-3 py-1.5 text-xs text-slate-600 hover:text-slate-800"
              >
                Cancelar
              </button>
              <button
                type="button"
                onClick={handleConfirmDeleteSubcategory}
                className="px-4 py-1.5 text-xs font-semibold bg-rose-600 text-white rounded-lg hover:bg-rose-700"
              >
                Confirmar y Eliminar
              </button>
            </div>
          </div>
        </div>
      )}

      {/* MODAL: Eliminar Categoría */}
      {catToDelete && (
        <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4">
          <div className="bg-white rounded-xl max-w-md w-full p-6 shadow-xl border border-slate-200 space-y-4">
            <div className="flex items-center gap-2 text-rose-600">
              <AlertTriangle className="w-5 h-5 shrink-0" />
              <h3 className="text-base font-bold text-slate-900">
                Eliminar Categoría "{catToDelete}"
              </h3>
            </div>

            <p className="text-xs text-slate-600 leading-relaxed">
              Esta categoría contiene{' '}
              <strong className="text-slate-900">
                {getProductCountByCategory(catToDelete)} productos
              </strong>
              . Si existen productos, deben ser transferidos a otra categoría:
            </p>

            {getProductCountByCategory(catToDelete) > 0 && (
              <div className="space-y-1 text-xs">
                <label className="font-semibold text-slate-700">Mover productos restantes a:</label>
                <select
                  value={targetCatForDelete}
                  onChange={(e) => setTargetCatForDelete(e.target.value)}
                  className="w-full text-xs p-2 bg-white border border-slate-300 rounded"
                >
                  {Object.keys(categories)
                    .filter((c) => c !== catToDelete)
                    .map((c) => (
                      <option key={c} value={c}>
                        {c}
                      </option>
                    ))}
                </select>
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setCatToDelete(null)}
                className="px-3 py-1.5 text-xs text-slate-600 hover:text-slate-800"
              >
                Cancelar
              </button>
              <button
                type="button"
                onClick={handleConfirmDeleteCategory}
                className="px-4 py-1.5 text-xs font-semibold bg-rose-600 text-white rounded-lg hover:bg-rose-700"
              >
                Eliminar Categoría
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
