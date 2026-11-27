export interface Product {
  id: string;
  sku: string;
  name: string;
  category: string;
  subcategory: string; // can be empty if directly attached to category
  stock: number;
  priceUsd: number | null; // null or undefined means "No especificado"
  compatibleProductIds: string[]; // List of IDs of compatible products in inventory
  notes?: string; // Additional compatibility details or external models (e.g. "FOR BJ3602-B-90")
  createdAt: string;
  updatedAt?: string;
}

export type CategoryHierarchy = Record<string, string[]>;

export type ViewMode = 'table' | 'grid';
export type Screen = 'dashboard' | 'create' | 'categories';

export interface AppSettings {
  usdExchangeRate: number; // e.g. 50.0 (tasa de cambio)
  currencySymbol: string;  // e.g. "Bs.", "$", "COP"
}
