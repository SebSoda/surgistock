import React, { useState } from 'react';
import { Screen, AppSettings } from '../types';
import { Plus, ArrowLeft, FolderTree, DollarSign, Check, X } from 'lucide-react';

interface HeaderProps {
  currentScreen: Screen;
  onNavigate: (screen: Screen) => void;
  totalProductsCount: number;
  settings: AppSettings;
  onUpdateExchangeRate: (newRate: number) => void;
}

export const Header: React.FC<HeaderProps> = ({
  currentScreen,
  onNavigate,
  totalProductsCount,
  settings,
  onUpdateExchangeRate,
}) => {
  const [isEditingRate, setIsEditingRate] = useState<boolean>(false);
  const [tempRate, setTempRate] = useState<string>(settings.usdExchangeRate.toString());

  const handleSaveRate = (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    const val = parseFloat(tempRate);
    if (!isNaN(val) && val > 0) {
      onUpdateExchangeRate(val);
      setIsEditingRate(false);
    }
  };

  return (
    <header className="sticky top-0 z-30 bg-white/95 backdrop-blur-md border-b border-slate-200">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        <div className="flex items-center justify-between gap-8 h-16">
          {/* Zone 1: Single text element Brand wordmark */}
          <div className="flex items-center gap-3 shrink-0">
            <button
              onClick={() => onNavigate('dashboard')}
              className="flex items-center gap-2.5 text-left group focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-600 rounded-lg p-1"
            >
              <div className="w-9 h-9 rounded-lg bg-cyan-700 text-white flex items-center justify-center font-bold text-lg tracking-tighter shadow-xs group-hover:bg-cyan-800 transition-colors">
                <span className="text-cyan-100">S</span>+
              </div>
              <div>
                <span className="text-lg font-bold tracking-tight text-slate-900 group-hover:text-cyan-700 transition-colors whitespace-nowrap">
                  SurgiStock
                </span>
                <span className="hidden sm:inline-block ml-2 text-xs font-normal text-slate-500">
                  Inventario Quirúrgico
                </span>
              </div>
            </button>
          </div>

          {/* Zone 2: Navigation Links (Clean single line typography) */}
          <nav className="hidden md:flex items-center gap-6 text-sm font-medium text-slate-600">
            <button
              onClick={() => onNavigate('dashboard')}
              className={`hover:text-slate-900 transition-colors whitespace-nowrap shrink-0 py-1 border-b-2 ${
                currentScreen === 'dashboard'
                  ? 'border-cyan-700 text-cyan-800 font-semibold'
                  : 'border-transparent'
              }`}
            >
              Catálogo ({totalProductsCount})
            </button>

            <button
              onClick={() => onNavigate('categories')}
              className={`hover:text-slate-900 transition-colors whitespace-nowrap shrink-0 py-1 border-b-2 ${
                currentScreen === 'categories'
                  ? 'border-cyan-700 text-cyan-800 font-semibold'
                  : 'border-transparent'
              }`}
            >
              Gestión de Categorías
            </button>

            <button
              onClick={() => onNavigate('create')}
              className={`hover:text-slate-900 transition-colors whitespace-nowrap shrink-0 py-1 border-b-2 ${
                currentScreen === 'create'
                  ? 'border-cyan-700 text-cyan-800 font-semibold'
                  : 'border-transparent'
              }`}
            >
              Registrar Producto
            </button>

            {/* Quick exchange rate tool */}
            <div className="flex items-center gap-1.5 pl-2 border-l border-slate-200 text-xs">
              {!isEditingRate ? (
                <button
                  onClick={() => {
                    setTempRate(settings.usdExchangeRate.toString());
                    setIsEditingRate(true);
                  }}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-100 hover:bg-slate-200 text-slate-700 font-mono transition-colors"
                  title="Clic para cambiar tasa dólar"
                >
                  <DollarSign className="w-3.5 h-3.5 text-cyan-700" />
                  <span>1 USD = {settings.usdExchangeRate.toFixed(2)} {settings.currencySymbol}</span>
                </button>
              ) : (
                <form onSubmit={handleSaveRate} className="flex items-center gap-1">
                  <span className="text-[11px] text-slate-500">Tasa:</span>
                  <input
                    type="number"
                    step="0.1"
                    min="0.1"
                    autoFocus
                    value={tempRate}
                    onChange={(e) => setTempRate(e.target.value)}
                    className="w-16 px-1.5 py-0.5 text-xs border border-cyan-400 rounded bg-white text-slate-900 font-mono"
                  />
                  <button type="submit" className="p-1 text-cyan-700 hover:text-cyan-900">
                    <Check className="w-3 h-3" />
                  </button>
                  <button
                    type="button"
                    onClick={() => setIsEditingRate(false)}
                    className="p-1 text-slate-400 hover:text-slate-600"
                  >
                    <X className="w-3 h-3" />
                  </button>
                </form>
              )}
            </div>
          </nav>

          {/* Zone 3: 1 Primary Action */}
          <div className="flex items-center gap-3 shrink-0">
            {currentScreen !== 'create' ? (
              <button
                onClick={() => onNavigate('create')}
                className="inline-flex items-center gap-2 px-4 py-2 text-xs font-semibold text-white bg-cyan-700 rounded-lg hover:bg-cyan-800 active:bg-cyan-900 transition-colors shadow-2xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-600 focus-visible:ring-offset-2 whitespace-nowrap shrink-0"
              >
                <Plus className="w-4 h-4" />
                <span>Nuevo Producto</span>
              </button>
            ) : (
              <button
                onClick={() => onNavigate('dashboard')}
                className="inline-flex items-center gap-2 px-4 py-2 text-xs font-medium text-slate-700 bg-slate-100 rounded-lg hover:bg-slate-200 active:bg-slate-300 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-400 whitespace-nowrap shrink-0"
              >
                <ArrowLeft className="w-4 h-4" />
                <span>Volver al Catálogo</span>
              </button>
            )}
          </div>
        </div>
      </div>
    </header>
  );
};
