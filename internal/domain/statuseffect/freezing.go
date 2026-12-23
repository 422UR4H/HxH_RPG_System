package statuseffect

import "github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"

// ColdState guarda o progresso entre cobranças. IntervalSeconds só é preenchido pelo Nen.
type ColdState struct {
	Mode             string
	IntervalSeconds  int
	Bar, Step        int
	Elapsed          int // segundos já corridos no intervalo
	Descents         int // pontos descidos desde a última saída de degrau
	UnconsciousRises int // subidas posteriores à entrada no degrau 5
}

// ColdInterval dá os segundos de história por ponto, ou zero sem ritmo válido.
func ColdInterval(p Params) int {
	switch p.Cold.Mode {
	case "sheltered":
		return 600
	case "warmed":
		return 240
	case "treated":
		return 120
	case "cold":
		if p.Cold.IntervalSeconds > 0 {
			return p.Cold.IntervalSeconds
		}
		if p.Intensity >= 1 && p.Intensity <= 5 {
			return [...]int{600, 240, 120, 60, 30}[p.Intensity-1]
		}
	}
	return 0
}

// AdvanceCold guarda a fração do intervalo e devolve quantos pontos a sessão precisa resolver.
func AdvanceCold(p *Params, seconds int) int {
	interval := ColdInterval(*p)
	if interval == 0 || seconds <= 0 {
		return 0
	}
	total := uint(p.Cold.Elapsed) + uint(seconds)
	p.Cold.Elapsed = int(total % uint(interval))
	return int(total / uint(interval))
}

func normalizeCold(in ParamsInput, edit bool) (Params, error) {
	c := ColdState{Mode: "cold"}
	if in.Cold != nil {
		if in.Cold.Mode != "" {
			c.Mode = in.Cold.Mode
		}
		c.IntervalSeconds = in.Cold.IntervalSeconds
		if !edit {
			c.Bar, c.Step = in.Cold.Bar, in.Cold.Step
		}
	}
	if c.Bar < 0 || c.Step < 0 || c.Step > 5 {
		return Params{}, errtext.Wrap(ErrInvalidParams, "Informe uma barra de frio válida e um degrau de 0 a 5.")
	}
	p := Params{Cold: c}
	if in.Intensity != nil {
		if *in.Intensity < 1 {
			return Params{}, errtext.Wrap(ErrInvalidParams, "A intensidade precisa ser 1 ou mais.")
		}
		if *in.Intensity > 5 || c.IntervalSeconds != 0 || c.Mode != "cold" {
			return Params{}, errtext.Wrap(ErrInvalidParams, "Escolha uma intensidade de 1 a 5 apenas no frio e sem intervalo próprio.")
		}
		p.Intensity = *in.Intensity
	}
	if c.Mode != "cold" && (c.IntervalSeconds != 0 || !edit && c.Bar == 0) {
		return Params{}, errtext.Wrap(ErrInvalidParams, "Para aquecer, informe uma barra positiva e deixe o intervalo em branco.")
	}
	if ColdInterval(p) == 0 {
		return Params{}, errtext.Wrap(ErrInvalidParams, "Escolha a intensidade do frio, um intervalo positivo de Nen ou um aquecimento.")
	}
	return p, nil
}

func preserveColdProgress(p *Params, old Params) error {
	c := &p.Cold
	c.Bar, c.Step, c.UnconsciousRises = old.Cold.Bar, old.Cold.Step, old.Cold.UnconsciousRises
	if c.Mode != "cold" {
		if c.Bar == 0 {
			return errtext.Wrap(ErrInvalidParams, "Não há frio para retirar.")
		}
		c.Descents = old.Cold.Descents
	}
	if (c.Mode == "cold") == (old.Cold.Mode == "cold") && ColdInterval(*p) == ColdInterval(old) {
		c.Elapsed = old.Cold.Elapsed
	}
	return nil
}
