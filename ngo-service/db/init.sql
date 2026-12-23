CREATE TABLE IF NOT EXISTS ngos (
    id SERIAL PRIMARY KEY,
    name VARCHAR(150) NOT NULL,
    email VARCHAR(100) UNIQUE NOT NULL,
    cause VARCHAR(100) NOT NULL, -- Ex: Proteção Animal, Educação, Fome
    city VARCHAR(100) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Seed (ONGs fictícias para demonstração). Idempotente: pode ser reaplicado.
INSERT INTO ngos (name, email, cause, city) VALUES
('Anjos de Patas', 'contato@anjosdepatas.org', 'Proteção Animal', 'Osasco'),
('Educa Mais', 'info@educamais.org', 'Educação', 'São Paulo'),
('Prato Cheio', 'contato@pratocheio.exemplo.org', 'Fome e Segurança Alimentar', 'Carapicuíba'),
('Verde Vivo', 'ola@verdevivo.exemplo.org', 'Meio Ambiente', 'Barueri'),
('Casa Aberta', 'contato@casaaberta.exemplo.org', 'Moradia', 'São Paulo'),
('Saúde na Comunidade', 'equipe@saudenacomunidade.exemplo.org', 'Saúde', 'Cotia')
ON CONFLICT (email) DO NOTHING;