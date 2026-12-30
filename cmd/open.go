package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/badtuxx/girus-cli/internal/browser"
	"github.com/badtuxx/girus-cli/internal/common"
	"github.com/badtuxx/girus-cli/internal/live"
)

var openCode bool

// openGirus abre a interface do Girus no navegador, em uma das telas dela. Todo
// ponto do CLI que abre o Girus passa por aqui.
//
// Quando a API exige o token do cluster, o navegador já chega autenticado. O que vai
// para ele é um código de uso único, pedido ao backend, que vale por dois minutos: o
// token nunca sai do girus. O código vai no fragmento do endereço, dentro de uma
// página local que some em seguida, e nunca na linha de comando do navegador.
func openGirus(ctx context.Context, path string) error {
	code := ""
	if live.Local() && live.TokenAccess(ctx).Required {
		var err error
		if code, err = live.SessionCode(ctx, 0); err != nil {
			fmt.Printf(common.T("Não foi possível pedir o código de acesso: %v\n", "No fue posible pedir el código de acceso: %v\n"), err)
		}
	}
	wrotePage, err := browser.Open(path, code)
	if wrotePage {
		cleanOpenLater()
		// A página local depende do navegador padrão conseguir ler arquivos desta máquina
		fmt.Printf(common.T("Se o navegador não abrir o Girus, abra %s e cole o código mostrado por girus open --codigo.\n",
			"Si el navegador no abre Girus, abra %s y pegue el código mostrado por girus open --codigo.\n"), browser.Frontend)
	}
	if err != nil && code != "" {
		// Como entrar quando o navegador não abre já autenticado
		return fmt.Errorf(common.T("%w. Para entrar, abra %s e cole o código mostrado por girus open --codigo",
			"%w. Para entrar, abra %s y pegue el código mostrado por girus open --codigo"), err, browser.Frontend)
	}
	return err
}

// commandContext devolve o contexto do comando. Um comando chamado por outro, e não
// pelo cobra, vem sem contexto.
func commandContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// cleanOpenLater deixa um processo à parte para apagar a página de abertura: este
// aqui costuma terminar antes de o navegador acabar de abrir.
func cleanOpenLater() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	cleaner := exec.Command(self, cleanOpenCmd.Use)
	if cleaner.Start() == nil {
		_ = cleaner.Process.Release()
	}
}

var cleanOpenCmd = &cobra.Command{
	Use:    "limpar-abertura",
	Hidden: true,
	Args:   cobra.NoArgs,
	Run: func(*cobra.Command, []string) {
		// Fechar o terminal ou apertar Ctrl+C não pode deixar a página no disco
		signal.Ignore(os.Interrupt, syscall.SIGHUP)
		time.Sleep(browser.PageLife)
		browser.Sweep(browser.PageLife - 5*time.Second)
	},
}

var openCmd = &cobra.Command{
	Use:   "open [lab]",
	Short: common.T("Abre o Girus no navegador, já autenticado", "Abre Girus en el navegador, ya autenticado"),
	Long: common.T(`Abre o Girus no navegador. Com o nome de um laboratório, abre direto nele:

  girus open
  girus open linux-comandos-basicos

O Girus só abre para quem tem o cluster. A API exige a prova de um token que fica em um
Secret do cluster, e este comando pede a ela um código de uso único e leva o navegador
até o Girus já autenticado. Abrir o endereço na mão mostra uma tela pedindo para voltar
ao terminal.

Para abrir de outra máquina, ou em um navegador que não é o padrão, rode
girus open --codigo e cole o código nessa tela. O código vale por 5 minutos e uma vez
só. Até ser usado, quem o tem abre o seu Girus: não o mostre em tela compartilhada.`,
		`Abre Girus en el navegador. Con el nombre de un laboratorio, lo abre directamente en él:

  girus open
  girus open linux-comandos-basicos

Girus solo se abre para quien tiene el clúster. La API exige la prueba de un token guardado
en un Secret del clúster, y este comando le pide un código de un solo uso y lleva el
navegador hasta Girus ya autenticado. Abrir la dirección a mano muestra una pantalla que
pide volver a la terminal.

Para abrir desde otra máquina, o en un navegador que no es el predeterminado, ejecute
girus open --codigo y pegue el código en esa pantalla. El código dura 5 minutos y sirve una
sola vez. Hasta que se use, quien lo tenga abre su Girus: no lo muestre en pantalla compartida.`),
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if openCode {
			if len(args) > 0 {
				return errors.New(common.T("use --codigo sem o nome do laboratório", "use --codigo sin el nombre del laboratorio"))
			}
			return printCode(ctx)
		}
		path := "/"
		if len(args) == 1 {
			lab, err := browser.LabPath(args[0])
			if err != nil {
				return errors.New(common.T("nome de laboratório inválido. Veja os nomes com: girus list labs", "nombre de laboratorio inválido. Vea los nombres con: girus list labs"))
			}
			path = lab
		}
		if err := ensureBackend(ctx); err != nil {
			return err
		}
		if err := ensureWeb(ctx); err != nil {
			return err
		}
		fmt.Println(common.T("Abrindo o Girus no navegador.", "Abriendo Girus en el navegador."))
		return openGirus(ctx, path)
	},
}

// codeValidity é quanto vale o código de girus open --codigo: tempo para levar até
// outra máquina e colar. É o máximo que o backend aceita.
const codeValidity = 5 * time.Minute

// printCode pede um código de uso único e o mostra, para colar na tela do Girus. Só
// o código vai para a saída padrão; os avisos vão para a saída de erro.
func printCode(ctx context.Context) error {
	if err := ensureBackend(ctx); err != nil {
		return err
	}
	if err := ensureWeb(ctx); err != nil {
		return err
	}
	if access := live.TokenAccess(ctx); !live.Local() || !access.Required {
		fmt.Fprintf(os.Stderr, common.T(
			"Este Girus não exige código: o cluster foi criado antes do token. Abra %s no navegador.\n",
			"Este Girus no exige código: el clúster fue creado antes del token. Abra %s en el navegador.\n"), browser.Frontend)
		return nil
	}
	code, err := live.SessionCode(ctx, codeValidity)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, common.T(
		"Cole este código na tela \"Abra o Girus pelo terminal\". Ele vale por 5 minutos e uma vez só.\nAté ser usado, quem tem o código abre o seu Girus, com terminal de administrador nos\nlaboratórios: não o mostre em tela compartilhada.\n",
		"Pegue este código en la pantalla de Girus que pide volver a la terminal. Dura 5 minutos y sirve una sola vez.\nHasta que se use, quien tenga el código abre su Girus, con terminal de administrador en los\nlaboratorios: no lo muestre en pantalla compartida.\n"))
	fmt.Println(code)
	return nil
}

func init() {
	openCmd.Flags().BoolVar(&openCode, "codigo", false, common.T("Só mostra um código de uso único para colar na tela do Girus", "Solo muestra un código de un solo uso para pegar en la pantalla de Girus"))
	rootCmd.AddCommand(openCmd, cleanOpenCmd)
}
