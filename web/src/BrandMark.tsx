import mascot from '../../desktop/wails/assets/128x128.png';

export function BrandMark() {
  return (
    <img src={mascot} alt="" draggable={false} width={128} height={128}
      className="size-[calc(var(--nav-item-height)_-_10px)] flex-none object-contain" />
  );
}
