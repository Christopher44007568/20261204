package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"emailsafe/internal/scanner"
	"emailsafe/internal/session"
)

func cmdFix(args []string) error {
	fs := flag.NewFlagSet("fix", flag.ContinueOnError)
	auto := fs.Bool("auto", false, "非交互：一次性预览并确认全部修复")
	confirmOut := fs.String("o", "", "确认后将修复结果写入该路径（默认覆盖原文件）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		failFlag(fs, "fix 需要一个模板文件参数")
	}
	path := fs.Arg(0)
	html, err := readTemplate(path)
	if err != nil {
		return err
	}
	sess := session.New(html, scanner.DefaultRules())

	if *auto {
		return runAuto(sess, path, *confirmOut)
	}
	return runInteractive(sess, path, *confirmOut)
}

func runAuto(sess *session.Session, path, out string) error {
	rd, report := sess.BeginRound()
	fmt.Printf("第 %d 轮修复开始，初始问题 %d 个\n", rd.ID, report.Total)

	previewFile, remaining, _, err := sess.Preview()
	if err != nil {
		return err
	}
	defer os.Remove(previewFile)
	fmt.Printf("安全预览: 剩余问题 %d（无外部请求，临时预览 %s）\n", remaining, previewFile)

	fixed, finalRemaining, finalReport, err := sess.ConfirmRound()
	if err != nil {
		return err
	}
	if finalRemaining != remaining {
		return fmt.Errorf("剩余数量不一致: 预览=%d 确认后=%d", remaining, finalRemaining)
	}
	target := out
	if target == "" {
		target = path
	}
	if err := os.WriteFile(target, sess.CurrentHTML(), 0o600); err != nil {
		return err
	}
	fmt.Printf("已确认: 修复 %d 个，剩余 %d 个；轮次专属状态已销毁\n", fixed, finalRemaining)
	fmt.Printf("重新扫描校验: %d 个问题（与预览一致）\n", finalReport.Total)
	return nil
}

func runInteractive(sess *session.Session, path, out string) error {
	rd, report := sess.BeginRound()
	fmt.Printf("第 %d 轮修复开始，共 %d 个问题。输入 h 查看命令。\n", rd.ID, report.Total)
	in := bufio.NewReader(os.Stdin)
	confirmed := false

	for {
		fmt.Print("\n[预览 p / 切换 t <id> / 确认 c / 取消 x / 列表 l / 帮助 h] > ")
		line, err := in.ReadString('\n')
		if err != nil {
			// EOF without confirmation behaves like cancel: restore original.
			_, _ = sess.CancelRound()
			fmt.Println("\n输入结束，按取消处理，已恢复原模板。")
			return nil
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "l":
			printReport(report)
		case "p":
			f, remaining, _, perr := sess.Preview()
			if perr != nil {
				return perr
			}
			fmt.Printf("安全预览（离线）: 剩余问题 %d，预览文件 %s\n", remaining, f)
		case "t":
			if len(fields) < 2 {
				fmt.Println("用法: t <问题ID> [on|off]")
				continue
			}
			id, convErr := strconv.Atoi(fields[1])
			if convErr != nil {
				fmt.Println("问题 ID 必须是数字")
				continue
			}
			include := true
			if len(fields) > 2 && fields[2] == "off" {
				include = false
			}
			if terr := sess.Toggle(id, include); terr != nil {
				fmt.Println("切换失败:", terr)
				continue
			}
			fmt.Printf("问题 #%d 修复选择已更新为 include=%v（旧预览已销毁，需重新 p）\n", id, include)
		case "c":
			f, remaining, _, perr := sess.Preview()
			if perr != nil {
				return perr
			}
			fixed, finalRemaining, finalReport, cerr := sess.ConfirmRound()
			if cerr != nil {
				return cerr
			}
			_ = os.Remove(f)
			target := out
			if target == "" {
				target = path
			}
			if werr := os.WriteFile(target, sess.CurrentHTML(), 0o600); werr != nil {
				return werr
			}
			fmt.Printf("已确认: 修复 %d 个，剩余 %d 个（重新扫描 %d，与预览 %d 一致）\n",
				fixed, finalRemaining, finalReport.Total, remaining)
			fmt.Println("保留下来的表单控件已加 type=button 与 disabled，不可执行；本轮专属状态已销毁。")
			confirmed = true
		case "x":
			if _, cerr := sess.CancelRound(); cerr != nil {
				return cerr
			}
			fmt.Println("已取消并恢复原模板，本轮专属状态已销毁；文件未被修改。")
		case "h":
			fmt.Println("p=安全预览  t <id> [on|off]=切换修复项  c=确认并写入  x=取消恢复  l=列表  h=帮助")
		default:
			fmt.Println("未知命令，输入 h 查看帮助")
		}
		if confirmed || sess.ActiveRound() == nil {
			break
		}
	}
	return nil
}
