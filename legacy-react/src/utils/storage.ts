import { CategoryHierarchy, Product, AppSettings } from '../types';
import { INITIAL_CATEGORIES, INITIAL_PRODUCTS, INITIAL_SETTINGS } from '../data/initialData';

const PRODUCTS_KEY = 'surgistock_products_v2';
const CATEGORIES_KEY = 'surgistock_categories_v2';
const SETTINGS_KEY = 'surgistock_settings_v2';

export function loadStoredProducts(): Product[] {
  try {
    const raw = localStorage.getItem(PRODUCTS_KEY);
    if (!raw) {
      saveStoredProducts(INITIAL_PRODUCTS);
      return INITIAL_PRODUCTS;
    }
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed) && parsed.length > 0) {
      // Ensure compatibleProductIds and priceUsd exist on each item
      return parsed.map((p: any) => ({
        ...p,
        priceUsd: p.priceUsd !== undefined ? p.priceUsd : null,
        compatibleProductIds: Array.isArray(p.compatibleProductIds) ? p.compatibleProductIds : [],
        subcategory: p.subcategory || '',
      }));
    }
    return INITIAL_PRODUCTS;
  } catch (error) {
    console.warn('Error reading products from localStorage, loading initial seed data', error);
    return INITIAL_PRODUCTS;
  }
}

export function saveStoredProducts(products: Product[]): void {
  try {
    localStorage.setItem(PRODUCTS_KEY, JSON.stringify(products));
  } catch (error) {
    console.error('Failed to save products to localStorage', error);
  }
}

export function loadStoredCategories(): CategoryHierarchy {
  try {
    const raw = localStorage.getItem(CATEGORIES_KEY);
    if (!raw) {
      saveStoredCategories(INITIAL_CATEGORIES);
      return INITIAL_CATEGORIES;
    }
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === 'object' && Object.keys(parsed).length > 0) {
      return parsed;
    }
    return INITIAL_CATEGORIES;
  } catch (error) {
    console.warn('Error reading categories from localStorage, loading initial seed data', error);
    return INITIAL_CATEGORIES;
  }
}

export function saveStoredCategories(categories: CategoryHierarchy): void {
  try {
    localStorage.setItem(CATEGORIES_KEY, JSON.stringify(categories));
  } catch (error) {
    console.error('Failed to save categories to localStorage', error);
  }
}

export function loadStoredSettings(): AppSettings {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY);
    if (!raw) {
      saveStoredSettings(INITIAL_SETTINGS);
      return INITIAL_SETTINGS;
    }
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed.usdExchangeRate === 'number') {
      return parsed;
    }
    return INITIAL_SETTINGS;
  } catch {
    return INITIAL_SETTINGS;
  }
}

export function saveStoredSettings(settings: AppSettings): void {
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
  } catch (error) {
    console.error('Failed to save settings to localStorage', error);
  }
}

export function resetToSeedData(): {
  products: Product[];
  categories: CategoryHierarchy;
  settings: AppSettings;
} {
  try {
    localStorage.removeItem(PRODUCTS_KEY);
    localStorage.removeItem(CATEGORIES_KEY);
    localStorage.removeItem(SETTINGS_KEY);
  } catch (e) {
    console.error(e);
  }
  saveStoredProducts(INITIAL_PRODUCTS);
  saveStoredCategories(INITIAL_CATEGORIES);
  saveStoredSettings(INITIAL_SETTINGS);
  return {
    products: INITIAL_PRODUCTS,
    categories: INITIAL_CATEGORIES,
    settings: INITIAL_SETTINGS,
  };
}

export function exportInventoryToCSV(products: Product[], rate: number, symbol: string): void {
  const headers = [
    'Código (SKU)',
    'Nombre',
    'Categoría',
    'Subcategoría',
    'Stock',
    'Precio USD',
    `Precio Local (${symbol})`,
    'Estado Venta',
    'Compatibilidad SKUs',
    'Notas Técnicas',
    'Fecha Registro',
  ];

  const rows = products.map((p) => {
    const priceText = p.priceUsd !== null && p.priceUsd !== undefined ? `$${p.priceUsd.toFixed(2)}` : 'No especificado';
    const localPriceText =
      p.priceUsd !== null && p.priceUsd !== undefined
        ? `${symbol} ${(p.priceUsd * rate).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
        : 'N/A';
    const saleStatus = p.priceUsd !== null && p.priceUsd !== undefined ? 'Disponible para Venta' : 'No Disponible para Venta';
    const compatSkus = p.compatibleProductIds.join('; ');

    return [
      `"${p.sku.replace(/"/g, '""')}"`,
      `"${p.name.replace(/"/g, '""')}"`,
      `"${p.category.replace(/"/g, '""')}"`,
      `"${(p.subcategory || '(Sin subcategoría)').replace(/"/g, '""')}"`,
      p.stock.toString(),
      `"${priceText}"`,
      `"${localPriceText}"`,
      `"${saleStatus}"`,
      `"${compatSkus}"`,
      `"${(p.notes || '').replace(/"/g, '""')}"`,
      `"${new Date(p.createdAt).toLocaleDateString()}"`,
    ];
  });

  const csvContent = '\uFEFF' + [headers.join(','), ...rows.map((r) => r.join(','))].join('\n');
  const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.setAttribute('href', url);
  link.setAttribute('download', `inventario_quirurgico_${new Date().toISOString().split('T')[0]}.csv`);
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}
