/** Símbolo SolidaryTech: coração com uma rede de três nós (pessoas e serviços conectados). */
export function LogoMark({ size = 36, title }: { size?: number; title?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 48 48" role={title ? 'img' : undefined} aria-hidden={title ? undefined : true}>
      {title && <title>{title}</title>}
      <path
        d="M24 42C11 33 4 25.5 4 16.5 4 10.2 8.8 5.5 14.6 5.5c3.9 0 7.1 2 9.4 5.2 2.3-3.2 5.5-5.2 9.4-5.2C39.2 5.5 44 10.2 44 16.5 44 25.5 37 33 24 42Z"
        fill="var(--coral-500)"
      />
      <path
        d="M15.5 17.5h17M15.5 17.5 24 30M32.5 17.5 24 30"
        stroke="var(--cream)"
        strokeWidth="2.2"
        strokeLinecap="round"
        fill="none"
      />
      <circle cx="15.5" cy="17.5" r="3.6" fill="var(--cream)" />
      <circle cx="32.5" cy="17.5" r="3.6" fill="var(--cream)" />
      <circle cx="24" cy="30" r="3.6" fill="var(--green-500)" stroke="var(--cream)" strokeWidth="2" />
    </svg>
  );
}

export function Logo({ size = 34 }: { size?: number }) {
  return (
    <span className="logo">
      <LogoMark size={size} />
      <span className="logo-word">
        Solidary<span>Tech</span>
      </span>
    </span>
  );
}
