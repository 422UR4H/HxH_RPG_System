package skilltest

import "github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"

// Os textos destes erros chegam ao mestre na tela: são frases em português, escritas para quem
// joga. Quem precisa dar mais detalhe usa errtext.Wrap, que mantém o sentinela para errors.Is.
var (
	// ErrInvalidSubject: o que se testa não está certo (perícia e atributo juntos ou nenhum,
	// nome que não existe, face fora do Tato).
	ErrInvalidSubject = errtext.Sentence("Escolha uma perícia ou um atributo para o teste.")
	// ErrInvalidDisplayMode: o modo de mostrar o teste não existe.
	ErrInvalidDisplayMode = errtext.Sentence("Esse modo de mostrar o teste não existe.")
)
