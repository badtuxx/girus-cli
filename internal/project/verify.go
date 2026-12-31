package project

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
	"github.com/badtuxx/girus-cli/internal/mesa"
)

// O juiz roda sempre neste namespace e neste container. O código do aluno não vai para
// outro lugar, mesmo que a resposta do backend peça.
const (
	judgeNamespace = "girus-juiz"
	judgeContainer = "juiz"
)

var judgePod = regexp.MustCompile(`^juiz-[a-z0-9][a-z0-9.-]{0,200}$`)

// Prazos e limites do acompanhamento. São variáveis para os testes.
var (
	pollEvery     = time.Second
	deliverWithin = 110 * time.Second // o juiz espera o código por 120 segundos
	graceAfter    = 5 * time.Minute   // subida do pod e limpeza, além do tempo do capítulo
)

const (
	maxLostPolls = 15
	maxLogLines  = 5000
)

// ErrCanceled indica que quem pediu a execução a interrompeu
var ErrCanceled = errors.New(common.Tr("ensaio cancelado"))

var errOverdue = errors.New(common.Tr("o ensaio passou do tempo e foi cancelado"))

// Observer recebe a execução a cada consulta, com as linhas novas do log
type Observer func(run *Run, lines []string)

// Verify pede uma execução, entrega o código ao juiz e acompanha até o fim. Com ctx
// cancelado, a execução é cancelada no Girus, e o erro é ErrCanceled. A execução volta
// junto com o erro sempre que ela chegou a existir.
func Verify(ctx context.Context, target *Target, snapshot *Snapshot, version string, observe Observer) (*Run, error) {
	// O pedido não é interrompido no meio: um Ctrl+C aqui deixaria uma execução que o
	// girus não sabe qual é
	detached := context.WithoutCancel(ctx)
	run, err := start(detached, target.Project.Slug, target.Chapter.ID, startRequest{
		Path: snapshot.Path, CommitSHA: snapshot.CommitSHA, Dirty: snapshot.Dirty,
		SnapshotSHA256: snapshot.SHA256, SnapshotBytes: snapshot.Bytes, Files: snapshot.Files,
		CLIVersion: version, Machine: thisMachine(ctx),
	})
	if err != nil {
		return nil, err
	}
	if !slugFormat.MatchString(run.ID) {
		return nil, errors.New(common.Tr("o Girus devolveu um resultado com nomes inválidos"))
	}
	ctx, stop := context.WithTimeoutCause(ctx, time.Duration(target.Chapter.Timeout)*time.Second+graceAfter, errOverdue)
	defer stop()

	last, err := follow(ctx, run, snapshot, observe)
	if err == nil {
		return last, nil
	}
	if ctx.Err() != nil {
		// A causa de um Ctrl+C é o próprio sinal, e não um erro para mostrar
		if err = ErrCanceled; errors.Is(context.Cause(ctx), errOverdue) {
			err = errOverdue
		}
	}
	var lost *lostError
	if errors.As(err, &lost) {
		return last, err // o Girus não responde: não há a quem pedir o cancelamento
	}
	detached, stopCancel := context.WithTimeout(detached, 15*time.Second)
	defer stopCancel()
	if cancelErr := Cancel(detached, run.ID); cancelErr != nil {
		return last, fmt.Errorf(common.Tr("%w. O Girus não confirmou o cancelamento: %v"), err, cancelErr)
	}
	last.Status = StatusCanceled
	return last, err
}

// lostError é a perda de contato com o backend no meio de uma execução
type lostError struct{ cause error }

func (e *lostError) Error() string {
	return fmt.Sprintf(common.Tr("o Girus parou de responder: %v. O ensaio pode ter continuado: veja com girus mesa history"), e.cause)
}

func follow(ctx context.Context, run *Run, snapshot *Snapshot, observe Observer) (*Run, error) {
	id, next, lost, delivered := run.ID, 0, 0, false
	var log []string
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return run, ctx.Err()
		case <-timer.C:
		}
		current, err := get(ctx, id, next)
		if ctx.Err() != nil {
			return run, ctx.Err()
		}
		if err != nil {
			var refusal *live.APIError
			gone := errors.As(err, &refusal) && refusal.Status == http.StatusNotFound
			if lost++; gone || lost >= maxLostPolls {
				return run, &lostError{err}
			}
			timer.Reset(pollEvery)
			continue
		}
		lost = 0
		lines := make([]string, 0, len(current.Log))
		for _, line := range current.Log {
			// O log vai para a tela e para o disco: o que parece segredo sai antes
			lines = append(lines, mesa.Redact(common.Clean(line, 2000)))
		}
		log = append(log, lines...)
		if len(log) > maxLogLines {
			log = log[len(log)-maxLogLines:]
		}
		next = max(next, current.NextLog)
		current.Log = log
		run = current
		observe(run, lines)
		if run.Finished() {
			return run, nil
		}
		if !delivered && run.Status == StatusWaiting && run.PodReady {
			if err := deliver(ctx, run, snapshot); err != nil {
				return settle(ctx, run, err)
			}
			delivered = true
		}
		timer.Reset(pollEvery)
	}
}

// settle decide o que vale quando a entrega falha: se o juiz já tinha terminado, o
// motivo está no resultado dele, e não no erro do kubectl
func settle(ctx context.Context, run *Run, failure error) (*Run, error) {
	if current, err := get(ctx, run.ID, run.NextLog); err == nil && current.Finished() {
		current.Log = run.Log
		return current, nil
	}
	return run, failure
}

// deliver manda o código para o juiz, pelo kubectl, e avisa que ele chegou inteiro
func deliver(ctx context.Context, run *Run, snapshot *Snapshot) error {
	if run.Namespace != judgeNamespace || !judgePod.MatchString(run.Pod) {
		return errors.New(common.Tr("o Girus devolveu um resultado com nomes inválidos"))
	}
	ctx, stop := context.WithTimeout(ctx, deliverWithin)
	defer stop()
	file, err := os.Open(snapshot.File)
	if err != nil {
		return err
	}
	defer file.Close()
	unpack := kubectl(ctx, "-n", judgeNamespace, "exec", "-i", run.Pod, "-c", judgeContainer, "--", "tar", "-xf", "-", "-C", "/work")
	unpack.Stdin = file
	if out, err := unpack.CombinedOutput(); err != nil {
		return deliveryError(out, err)
	}
	ready := kubectl(ctx, "-n", judgeNamespace, "exec", run.Pod, "-c", judgeContainer, "--", "touch", "/girus/ready")
	if out, err := ready.CombinedOutput(); err != nil {
		return deliveryError(out, err)
	}
	return nil
}

func deliveryError(out []byte, err error) error {
	return fmt.Errorf(common.Tr("não foi possível entregar o código ao juiz: %v %s"), err, common.Clean(strings.TrimSpace(string(out)), 500))
}
