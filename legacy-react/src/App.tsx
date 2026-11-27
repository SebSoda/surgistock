/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState } from 'react';
import { Product, CategoryHierarchy, Screen, AppSettings } from './types';
import {
  loadStoredProducts,
  saveStoredProducts,
  loadStoredCategories,
  saveStoredCategories,
  loadStoredSettings,
  saveStoredSettings,
  resetToSeedData,
  exportInventoryToCSV,
} from './utils/storage';
import { Header } from './components/Header';
import { Dashboard } from './components/Dashboard';
import { ProductForm } from './components/ProductForm';
import { CategoryManager } from './components/CategoryManager';
import { ProductDetailModal } from './components/ProductDetailModal';
import { CheckCircle2, Info, AlertCircle, X } from 'lucide-react';

interface ToastNotification {
  id: string;
  type: 'success' | 'info' | 'error';
  message: string;
}

export default function App() {
  const [products, setProducts] = useState<Product[]>(() => loadStoredProducts());
  const [categories, setCategories] = useState<CategoryHierarchy>(() => loadStoredCategories());
  const [settings, setSettings] = useState<AppSettings>(() => loadStoredSettings());
  const [currentScreen, setCurrentScreen] = useState<Screen>('dashboard');
  const [selectedProduct, setSelectedProduct] = useState<Product | null>(null);
  const [toasts, setToasts] = useState<ToastNotification[]>([]);

  // Show temporary toast message
  const showToast = (message: string, type: 'success' | 'info' | 'error' = 'success') => {
    const id = Date.now().toString() + Math.random().toString().slice(2, 6);
    setToasts((prev) => [...prev, { id, message, type }]);
    setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 4000);
  };

  // Update exchange rate
  const handleUpdateExchangeRate = (newRate: number) => {
    const updated = { ...settings, usdExchangeRate: newRate };
    setSettings(updated);
    saveStoredSettings(updated);
    showToast(`Tasa de cambio actualizada: 1 USD = ${newRate.toFixed(2)} ${settings.currencySymbol}`, 'info');
  };

  // Create Product Handler with deferred category registration
  const handleCreateProduct = (
    productData: Omit<Product, 'id' | 'createdAt'>,
    newCategoryToRegister?: string,
    newSubcategoryToRegister?: { category: string; subcategory: string }
  ) => {
    const newProduct: Product = {
      ...productData,
      id: `prod-${Date.now()}`,
      createdAt: new Date().toISOString(),
    };

    // Update products
    setProducts((prev) => {
      const updated = [newProduct, ...prev];
      saveStoredProducts(updated);
      return updated;
    });

    // Deferred category creation: only register now that product is actually created
    setCategories((prev) => {
      let updated = { ...prev };
      const cat = productData.category;
      const sub = productData.subcategory;

      if (!updated[cat]) {
        updated[cat] = sub ? [sub] : [];
      } else if (sub && !updated[cat].includes(sub)) {
        updated[cat] = [...updated[cat], sub];
      }

      saveStoredCategories(updated);
      return updated;
    });

    setCurrentScreen('dashboard');
    showToast(`Producto ${newProduct.sku} ("${newProduct.name}") guardado exitosamente.`);
  };

  // Rename Category
  const handleRenameCategory = (oldName: string, newName: string) => {
    if (!newName.trim() || oldName === newName) return;

    // Update categories
    setCategories((prev) => {
      const subs = prev[oldName] || [];
      const updated = { ...prev };
      delete updated[oldName];
      updated[newName] = subs;
      saveStoredCategories(updated);
      return updated;
    });

    // Update products belonging to this category
    setProducts((prev) => {
      const updated = prev.map((p) =>
        p.category === oldName ? { ...p, category: newName, updatedAt: new Date().toISOString() } : p
      );
      saveStoredProducts(updated);
      return updated;
    });

    showToast(`Categoría "${oldName}" renombrada a "${newName}".`, 'info');
  };

  // Rename Subcategory
  const handleRenameSubcategory = (category: string, oldName: string, newName: string) => {
    if (!newName.trim() || oldName === newName) return;

    setCategories((prev) => {
      const subs = prev[category] || [];
      const updatedSubs = subs.map((s) => (s === oldName ? newName : s));
      const updated = { ...prev, [category]: updatedSubs };
      saveStoredCategories(updated);
      return updated;
    });

    setProducts((prev) => {
      const updated = prev.map((p) =>
        p.category === category && p.subcategory === oldName
          ? { ...p, subcategory: newName, updatedAt: new Date().toISOString() }
          : p
      );
      saveStoredProducts(updated);
      return updated;
    });

    showToast(`Subcategoría "${oldName}" renombrada a "${newName}".`, 'info');
  };

  // Create Category directly
  const handleCreateCategory = (categoryName: string) => {
    const trimmed = categoryName.trim();
    if (!trimmed || categories[trimmed]) return;

    setCategories((prev) => {
      const updated = { ...prev, [trimmed]: [] };
      saveStoredCategories(updated);
      return updated;
    });
    showToast(`Categoría "${trimmed}" creada.`, 'info');
  };

  // Create Subcategory directly
  const handleCreateSubcategory = (categoryName: string, subcategoryName: string) => {
    const subTrimmed = subcategoryName.trim();
    if (!subTrimmed) return;

    setCategories((prev) => {
      const subs = prev[categoryName] || [];
      if (subs.includes(subTrimmed)) return prev;
      const updated = { ...prev, [categoryName]: [...subs, subTrimmed] };
      saveStoredCategories(updated);
      return updated;
    });
    showToast(`Subcategoría "${subTrimmed}" agregada a "${categoryName}".`, 'info');
  };

  // Delete Subcategory with safe reallocation
  const handleDeleteSubcategory = (
    categoryName: string,
    subcategoryName: string,
    destination: { action: 'attach_to_parent' | 'move_to_sub'; targetSubcategory?: string }
  ) => {
    // Remove from category list
    setCategories((prev) => {
      const subs = (prev[categoryName] || []).filter((s) => s !== subcategoryName);
      const updated = { ...prev, [categoryName]: subs };
      saveStoredCategories(updated);
      return updated;
    });

    // Reallocate affected products
    setProducts((prev) => {
      const updated = prev.map((p) => {
        if (p.category === categoryName && p.subcategory === subcategoryName) {
          return {
            ...p,
            subcategory: destination.action === 'move_to_sub' ? destination.targetSubcategory || '' : '',
            updatedAt: new Date().toISOString(),
          };
        }
        return p;
      });
      saveStoredProducts(updated);
      return updated;
    });

    showToast(
      destination.action === 'attach_to_parent'
        ? `Subcategoría eliminada. Los productos fueron anexados directamente a "${categoryName}".`
        : `Subcategoría eliminada. Los productos fueron reubicados en "${destination.targetSubcategory}".`,
      'info'
    );
  };

  // Delete Category
  const handleDeleteCategory = (categoryName: string, targetCategoryForProducts?: string) => {
    setCategories((prev) => {
      const updated = { ...prev };
      delete updated[categoryName];
      saveStoredCategories(updated);
      return updated;
    });

    if (targetCategoryForProducts) {
      setProducts((prev) => {
        const updated = prev.map((p) =>
          p.category === categoryName
            ? { ...p, category: targetCategoryForProducts, subcategory: '', updatedAt: new Date().toISOString() }
            : p
        );
        saveStoredProducts(updated);
        return updated;
      });
    }

    showToast(`Categoría "${categoryName}" eliminada.`, 'info');
  };

  // Move Product between categories
  const handleMoveProduct = (productId: string, newCategory: string, newSubcategory: string) => {
    setProducts((prev) => {
      const updated = prev.map((p) =>
        p.id === productId
          ? { ...p, category: newCategory, subcategory: newSubcategory, updatedAt: new Date().toISOString() }
          : p
      );
      saveStoredProducts(updated);
      return updated;
    });
    showToast(`Producto trasladado exitosamente a "${newCategory}" ${newSubcategory ? `> ${newSubcategory}` : ''}.`);
  };

  // Stock change
  const handleUpdateStock = (productId: string, newStock: number) => {
    setProducts((prev) => {
      const updated = prev.map((p) =>
        p.id === productId ? { ...p, stock: newStock, updatedAt: new Date().toISOString() } : p
      );
      saveStoredProducts(updated);
      return updated;
    });

    setSelectedProduct((prev) =>
      prev && prev.id === productId ? { ...prev, stock: newStock } : prev
    );
  };

  // Notes change
  const handleUpdateNotes = (productId: string, notes: string) => {
    setProducts((prev) => {
      const updated = prev.map((p) =>
        p.id === productId ? { ...p, notes, updatedAt: new Date().toISOString() } : p
      );
      saveStoredProducts(updated);
      return updated;
    });

    setSelectedProduct((prev) =>
      prev && prev.id === productId ? { ...prev, notes } : prev
    );
    showToast('Notas técnicas actualizadas.', 'info');
  };

  // Delete product
  const handleDeleteProduct = (productId: string) => {
    setProducts((prev) => {
      const updated = prev.filter((p) => p.id !== productId);
      saveStoredProducts(updated);
      return updated;
    });
    showToast('Producto dado de baja del inventario.', 'info');
  };

  // Reset to seed data
  const handleResetSeedData = () => {
    const reset = resetToSeedData();
    setProducts(reset.products);
    setCategories(reset.categories);
    setSettings(reset.settings);
    showToast('Catálogo y categorías restaurados a los datos semilla iniciales.', 'info');
  };

  // Export CSV
  const handleExportCSV = () => {
    exportInventoryToCSV(products, settings.usdExchangeRate, settings.currencySymbol);
    showToast('Archivo CSV generado con precios y compatibilidad.', 'info');
  };

  return (
    <div className="min-h-screen flex flex-col bg-slate-50 text-slate-900">
      {/* Top Bar Header */}
      <Header
        currentScreen={currentScreen}
        onNavigate={setCurrentScreen}
        totalProductsCount={products.length}
        settings={settings}
        onUpdateExchangeRate={handleUpdateExchangeRate}
      />

      {/* Main View Area */}
      <main className="flex-1">
        {currentScreen === 'dashboard' && (
          <Dashboard
            products={products}
            categories={categories}
            settings={settings}
            onNavigateToCreate={() => setCurrentScreen('create')}
            onNavigateToCategories={() => setCurrentScreen('categories')}
            onUpdateStock={handleUpdateStock}
            onSelectProduct={setSelectedProduct}
            onResetSeedData={handleResetSeedData}
            onExportCSV={handleExportCSV}
          />
        )}

        {currentScreen === 'create' && (
          <ProductForm
            categories={categories}
            products={products}
            settings={settings}
            onSubmit={handleCreateProduct}
            onCancel={() => setCurrentScreen('dashboard')}
          />
        )}

        {currentScreen === 'categories' && (
          <CategoryManager
            categories={categories}
            products={products}
            onRenameCategory={handleRenameCategory}
            onRenameSubcategory={handleRenameSubcategory}
            onCreateCategory={handleCreateCategory}
            onCreateSubcategory={handleCreateSubcategory}
            onDeleteSubcategory={handleDeleteSubcategory}
            onDeleteCategory={handleDeleteCategory}
            onMoveProduct={handleMoveProduct}
            onBackToDashboard={() => setCurrentScreen('dashboard')}
          />
        )}
      </main>

      {/* Product Detail Modal */}
      <ProductDetailModal
        product={selectedProduct}
        allProducts={products}
        settings={settings}
        onClose={() => setSelectedProduct(null)}
        onUpdateStock={handleUpdateStock}
        onUpdateNotes={handleUpdateNotes}
        onDeleteProduct={handleDeleteProduct}
        onSelectProductById={(id) => {
          const target = products.find((p) => p.id === id);
          if (target) setSelectedProduct(target);
        }}
      />

      {/* Toast Notification Container */}
      <div className="fixed bottom-5 right-5 z-50 space-y-2 max-w-sm pointer-events-none">
        {toasts.map((toast) => (
          <div
            key={toast.id}
            className="pointer-events-auto flex items-center justify-between gap-3 p-3.5 rounded-lg shadow-lg bg-slate-900 text-white text-xs font-medium border border-slate-700 animate-fadeIn"
          >
            <div className="flex items-center gap-2">
              {toast.type === 'success' && (
                <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />
              )}
              {toast.type === 'info' && <Info className="w-4 h-4 text-cyan-400 shrink-0" />}
              {toast.type === 'error' && (
                <AlertCircle className="w-4 h-4 text-rose-400 shrink-0" />
              )}
              <span>{toast.message}</span>
            </div>
            <button
              onClick={() => setToasts((prev) => prev.filter((t) => t.id !== toast.id))}
              className="text-slate-400 hover:text-white p-0.5 rounded"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        ))}
      </div>

      {/* Footer */}
      <footer className="bg-white border-t border-slate-200 py-6 text-xs text-slate-500">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 flex flex-col sm:flex-row items-center justify-between gap-3">
          <p>
            SurgiStock © 2026 · Sistema de Control e Inventario Quirúrgico · Persistencia Local Activa
          </p>
          <div className="flex items-center gap-4 text-slate-400">
            <span>Central de Esterilización</span>
            <span>·</span>
            <span>Quirófanos 1-8</span>
            <span>·</span>
            <span>Equipos Biomédicos</span>
          </div>
        </div>
      </footer>
    </div>
  );
}
