export const spacing = {
  xs: 4,
  sm: 8,
  md: 12,
  base: 16,
  lg: 20,
  xl: 24,
  xxl: 32,
  screenGutter: 14,
  headerHeight: 54,
  tabBarHeight: 58,
  borderRadiusSm: 8,
  borderRadiusMd: 12,
  borderRadiusLg: 16,
  borderRadiusFull: 9999
} as const;

export type SpacingTokens = typeof spacing;
