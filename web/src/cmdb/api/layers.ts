import { cmdbDelete, cmdbGet, cmdbPost, cmdbPut, type ListResponse } from './http';

// Configurable architectural layer dictionary.

export type TypeLayer = {
  code: string;
  name: string;
  name_en: string;
  color: string;
  dark_color: string;
  order: number;
  created_at?: string;
  updated_at?: string;
};

export type TypeLayerCreateInput = {
  code: string;
  name: string;
  name_en?: string;
  color: string;
  dark_color?: string;
};

export type TypeLayerUpdateInput = {
  name: string;
  name_en?: string;
  color: string;
  dark_color?: string;
};

export function listTypeLayers(): Promise<TypeLayer[]> {
  return cmdbGet<ListResponse<TypeLayer>>('/ci-type-layers').then((got) => got.items ?? []);
}

export function createTypeLayer(input: TypeLayerCreateInput): Promise<TypeLayer> {
  return cmdbPost<TypeLayer>('/ci-type-layers', input);
}

export function updateTypeLayer(code: string, input: TypeLayerUpdateInput): Promise<TypeLayer> {
  return cmdbPut<TypeLayer>(`/ci-type-layers/${encodeURIComponent(code)}`, input);
}

export function deleteTypeLayer(code: string): Promise<void> {
  return cmdbDelete(`/ci-type-layers/${encodeURIComponent(code)}`);
}

export function reorderTypeLayers(codes: string[]): Promise<TypeLayer[]> {
  return cmdbPut<ListResponse<TypeLayer>>('/ci-type-layers/order', { codes }).then((got) => got.items ?? []);
}
