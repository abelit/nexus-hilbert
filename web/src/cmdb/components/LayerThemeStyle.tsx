import { useLayerDefinitions } from '../lib/ci-layers';

// Injects the configurable layer colours as CSS custom properties. Existing
// badges, legends and graph accents all read --cmdb-layer-color, so updating
// a colour in the layer manager repaints them without rebuilding styles.
export function LayerThemeStyle() {
  const layers = useLayerDefinitions();
  const css = layers
    .map((layer) => {
      const dark = layer.dark_color || layer.color;
      return `.cmdb-layer[data-layer="${layer.code}"] { --cmdb-layer-color: ${layer.color}; }\nhtml.dark .cmdb-layer[data-layer="${layer.code}"] { --cmdb-layer-color: ${dark}; }`;
    })
    .join('\n');
  return <style data-cmdb-layer-theme>{css}</style>;
}
