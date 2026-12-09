package types

import (
	"fault/ast"
	"fault/listener"
	"fault/preprocess"
	"strings"
	"testing"
)

func TestAddOK(t *testing.T) {
	test := `spec test1;
			def test = flow{
				x: func{2+2;},
				y: func{2+3.1;},
				z: func{
					b = 1+2;
					b + unknown(a);
				},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	spec := checker.SpecStructs["test1"]
	testv, _ := spec.FetchFlow("test")
	x := testv["x"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression

	if x.(*ast.InfixExpression).InferredType.Type != "INT" {
		t.Fatalf("Constant x does not have an int type. got=%T", x)
	}

	if x.(*ast.InfixExpression).Right.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("right node does not have an int type. got=%T", x.(*ast.InfixExpression).Right)
	}

	if x.(*ast.InfixExpression).Left.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("left node does not have an int type. got=%T", x.(*ast.InfixExpression).Left)
	}

	y := testv["y"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression

	if y.(*ast.InfixExpression).InferredType.Type != "FLOAT" {
		t.Fatalf("Constant y does not have a float type. got=%T", y)
	}

	if y.(*ast.InfixExpression).Right.(*ast.FloatLiteral).InferredType.Type != "FLOAT" {
		t.Fatalf("right y node does not have an int type. got=%T", y.(*ast.InfixExpression).Right)
	}

	if y.(*ast.InfixExpression).Left.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("left y node does not have an int type. got=%T", y.(*ast.InfixExpression).Left)
	}

	z := testv["z"].(*ast.FunctionLiteral).Body.Statements[1].(*ast.ExpressionStatement).Expression

	if z.(*ast.InfixExpression).InferredType.Type != "INT" {
		t.Fatalf("Constant z does not have a int type. got=%T", z)
	}

	if z.(*ast.InfixExpression).Right.(*ast.Unknown).InferredType.Type != "UNKNOWN" {
		t.Fatalf("right z node does not have a type unknown. got=%T", z.(*ast.InfixExpression).Right)
	}
}

func TestTypeError(t *testing.T) {
	test := `spec test1;
			def test = stock {
				x: func{2+"2";},
			};
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatalf("Type checking failed to catch int string mismatch.")
	}
}

func TestStructTypeError(t *testing.T) {
	test := `spec test1;
			def foo = stock{
				bar: 5,
			};

			def fizz = stock{
				buzz: new foo,
				bash: func{
					buzz.bar <- 2;
				},
			};
	`
	_, err := prepTest(test, true)

	actual := "stock is the store of values, stock test1_fizz should be a flow"

	if err == nil {
		t.Fatalf("Type checking failed to catch invalid expression. Error is nil")
	}

	if err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestInstanceError(t *testing.T) {
	test := `spec test1;
			def foo = stock{
				bar: 5,
			};

			def fizz = flow{
				buzz: new foo,
				bash: func{
					buzz <- 2;
				},
			};
	`
	_, err := prepTest(test, true)

	actual := "can't find node [test1 fizz buzz] test1:9:5"

	if err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestComplex(t *testing.T) {
	test := `spec test1;
			def test = flow{
				x: func{(2.1*8)+2.3/(5-2);},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	testv, _ := consts.FetchFlow("test")
	x := testv["x"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression

	if x.(*ast.InfixExpression).InferredType.Type != "FLOAT" {
		t.Fatalf("Constant x does not have an float type. got=%T", x)
	}

	if x.(*ast.InfixExpression).InferredType.Scope != 10 {
		t.Fatalf("Constant x has the wrong scope. got=%d", x.(*ast.InfixExpression).InferredType.Scope)
	}

}

func TestScopes(t *testing.T) {
	test := `spec test1;
			const x = 2.2;
			const y = 2.0200;
			const z = uncertain(10, 5.2);
			const a = .005;
			const b = 103.40000;
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	x, _ := consts.FetchConstant("x")

	if x.(*ast.FloatLiteral).InferredType.Scope != 10 {
		t.Fatalf("Constant x has the wrong scope. got=%d", x.(*ast.FloatLiteral).InferredType.Scope)
	}

	y, _ := consts.FetchConstant("y")
	if y.(*ast.FloatLiteral).InferredType.Scope != 100 {
		t.Fatalf("Constant y has the wrong scope. got=%d", y.(*ast.FloatLiteral).InferredType.Scope)
	}

	z, _ := consts.FetchConstant("z")
	if z.(*ast.Uncertain).InferredType.Scope != 0 {
		t.Fatalf("Constant z has the wrong scope. got=%d", z.(*ast.Uncertain).InferredType.Scope)
	}

	if z.(*ast.Uncertain).InferredType.Parameters[0].Scope != 1 {
		t.Fatalf("Constant z mean has the wrong scope. got=%d", z.(*ast.Uncertain).InferredType.Parameters[0].Scope)
	}

	if z.(*ast.Uncertain).InferredType.Parameters[1].Scope != 10 {
		t.Fatalf("Constant z sigma has the wrong scope. got=%d", z.(*ast.Uncertain).InferredType.Parameters[1].Scope)
	}

	a, _ := consts.FetchConstant("a")
	if a.(*ast.FloatLiteral).InferredType.Scope != 1000 {
		t.Fatalf("Constant a has the wrong scope. got=%d", a.(*ast.FloatLiteral).InferredType.Scope)
	}

	b, _ := consts.FetchConstant("b")
	if b.(*ast.FloatLiteral).InferredType.Scope != 10 {
		t.Fatalf("Constant b has the wrong scope. got=%d", b.(*ast.FloatLiteral).InferredType.Scope)
	}

}

func TestTypesInStruct(t *testing.T) {
	test := `spec test1;
			const a = 2.3;
			
			def foo = stock{
				foosh: 3,
				bar: "hello!",
				fizz: a,
				fizz2: -a,
			};

			def zoo = flow{
				con: new foo,
				rate: func{
					con.foosh + 2;
				},
				rate2: func{
					2 - a;
					a - 2;
				},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	str := checker.SpecStructs["test1"]

	fooStock, _ := str.FetchStock("foo")
	if fooStock == nil {
		t.Fatal("stock foo not stored in symbol table correctly.")
	}

	if fooStock["foosh"].(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("stock property not typed correctly. got=%s", fooStock["foosh"].(*ast.IntegerLiteral).InferredType.Type)
	}

	if fooStock["bar"].(*ast.StringLiteral).InferredType.Type != "STRING" {
		t.Fatalf("stock property not typed correctly. got=%s", fooStock["bar"].(*ast.StringLiteral).InferredType.Type)
	}

	if fooStock["fizz"].(*ast.Identifier).InferredType.Type != "FLOAT" {
		t.Fatalf("stock property not typed correctly. got=%s", fooStock["fizz"].(*ast.Identifier).InferredType.Type)
	}

	if fooStock["fizz2"].(*ast.PrefixExpression).InferredType.Type != "FLOAT" {
		t.Fatalf("stock property not typed correctly. got=%s", fooStock["fizz2"].(*ast.PrefixExpression).InferredType.Type)
	}

	zooFlow, _ := str.FetchFlow("zoo")
	if zooFlow == nil {
		t.Fatal("flow zoo not stored in symbol table correctly.")
	}

	if zooFlow["con"].(*ast.StructInstance).Type() != "STOCK" {
		t.Fatalf("flow property not typed correctly. got=%s", zooFlow["con"].(*ast.StructInstance).Type())
	}

	if zooFlow["rate"].(*ast.FunctionLiteral).Body.InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", zooFlow["rate"].(*ast.FunctionLiteral).Body.InferredType.Type)
	}

	infix, ok := zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("expecting a infix expression. got=%T", zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression)
	}
	if infix.Right.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix.Right.(*ast.IntegerLiteral).InferredType.Type)
	}

	if infix.Left.(*ast.ParameterCall).InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix.Left.(*ast.ParameterCall).InferredType.Type)
	}

	if zooFlow["rate2"].(*ast.FunctionLiteral).Body.InferredType.Type != "FLOAT" {
		t.Fatalf("flow property not typed correctly. got=%s", zooFlow["rate2"].(*ast.FunctionLiteral).Body.InferredType.Type)
	}

	infix2, ok := zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[1].(*ast.ExpressionStatement).Expression.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("expecting a infix expression. got=%T", zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[1].(*ast.ExpressionStatement).Expression)
	}
	if infix2.Right.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix2.Right.(*ast.IntegerLiteral).InferredType.Type)
	}

	if infix2.Left.(*ast.Identifier).InferredType.Type != "FLOAT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix2.Left.(*ast.Identifier).InferredType.Type)
	}

	infix3, ok := zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("expecting a infix expression. got=%T", zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression)
	}
	if infix3.Right.(*ast.Identifier).InferredType.Type != "FLOAT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix3.Right.(*ast.Identifier).InferredType.Type)
	}

	if infix3.Left.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", infix3.Left.(*ast.IntegerLiteral).InferredType.Type)
	}
}

func TestNils(t *testing.T) {
	test := `spec test1;
			def test = flow{
			x:func{nil + 3;},
			y:func{4 + nil;},
			z:func{nil + nil;},
			};`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	testv, _ := consts.FetchFlow("test")
	x := testv["x"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression

	if x.(*ast.InfixExpression).InferredType.Type != "INT" {
		t.Fatalf("Constant x does not have an int type. got=%s", x.(*ast.InfixExpression).InferredType.Type)
	}

	if x.(*ast.InfixExpression).Right.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("x right node does not have an int type. got=%s", x.(*ast.InfixExpression).Right.(*ast.IntegerLiteral).InferredType.Type)
	}

	if x.(*ast.InfixExpression).Left.(*ast.Nil).InferredType.Type != "NIL" {
		t.Fatalf("x left node does not have an nil type. got=%s", x.(*ast.InfixExpression).Left.(*ast.Nil).InferredType.Type)
	}

	y := testv["y"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression
	if y.(*ast.InfixExpression).InferredType.Type != "INT" {
		t.Fatalf("Constant y does not have an int type. got=%s", y.(*ast.InfixExpression).InferredType.Type)
	}

	if y.(*ast.InfixExpression).Right.(*ast.Nil).InferredType.Type != "NIL" {
		t.Fatalf("y right node does not have an nil type. got=%s", y.(*ast.InfixExpression).Right.(*ast.Nil).InferredType.Type)
	}

	if y.(*ast.InfixExpression).Left.(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("y left node does not have an int type. got=%s", y.(*ast.InfixExpression).Left.(*ast.IntegerLiteral).InferredType.Type)
	}
	z := testv["z"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression
	if z.(*ast.InfixExpression).InferredType.Type != "NIL" {
		t.Fatalf("Constant z does not have a nil type. got=%s", z.(*ast.InfixExpression).InferredType.Type)
	}

	if z.(*ast.InfixExpression).Right.(*ast.Nil).InferredType.Type != "NIL" {
		t.Fatalf("z right node does not have a nil type. got=%s", z.(*ast.InfixExpression).Right.(*ast.Nil).InferredType.Type)
	}

	if z.(*ast.InfixExpression).Left.(*ast.Nil).InferredType.Type != "NIL" {
		t.Fatalf("z left node does not have a nil type. got=%s", z.(*ast.InfixExpression).Left.(*ast.Nil).InferredType.Type)
	}
}

func TestInConditionals(t *testing.T) {
	test := `spec test1;
			def foo = stock{
				foosh: 3,
				bar: "hello!",
			};

			def zoo = flow{
				con: new foo,
				rate: func{
					if con.foosh == 3 {
						2;
					}else if con.foosh == 5{
						false;
					}else{
						nil;
					}
				},
				rate2: func{
					if con.foosh == 3 {
						2+2;
					}else if con.foosh == 5{
						7*8;
					}else{
						5.333 / 3 * 2;
					}
				},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	str := checker.SpecStructs["test1"]

	zooFlow, _ := str.FetchFlow("zoo")
	if zooFlow == nil {
		t.Fatal("flow zoo not stored in symbol table correctly.")
	}

	if zooFlow["rate"].(*ast.FunctionLiteral).Body.InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", zooFlow["rate"].(*ast.FunctionLiteral).Body.InferredType.Type)
	}

	if zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).InferredType.Type != "INT" {
		t.Fatalf("flow property not typed correctly. got=%s", zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).InferredType.Type)
	}

	ife, ok := zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
	if !ok {
		t.Fatalf("expecting a If expression. got=%T", zooFlow["rate"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression)
	}

	if ife.InferredType.Type != "INT" {
		t.Fatalf("if expression not typed correctly. got=%s", ife.InferredType.Type)
	}

	if ife.Condition.(*ast.InfixExpression).InferredType.Type != "BOOL" {
		t.Fatalf("if condition not typed correctly. got=%s", ife.Condition.(*ast.InfixExpression).InferredType.Type)
	}

	if ife.Consequence.InferredType.Type != "INT" {
		t.Fatalf("if consequence block not typed correctly. got=%s", ife.Consequence.InferredType.Type)
	}

	if ife.Elif.InferredType.Type != "BOOL" {
		t.Fatalf("if else if block not typed correctly. got=%s", ife.Elif.InferredType.Type)
	}

	if ife.Elif.Condition.(*ast.InfixExpression).InferredType.Type != "BOOL" {
		t.Fatalf("if else if condition not typed correctly. got=%s", ife.Elif.Condition.(*ast.InfixExpression).InferredType.Type)
	}

	if ife.Elif.Consequence.InferredType.Type != "BOOL" {
		t.Fatalf("if else if consequence block not typed correctly. got=%s", ife.Elif.Consequence.InferredType.Type)
	}

	if ife.Elif.Alternative.InferredType.Type != "NIL" {
		t.Fatalf("if alternative block not typed correctly. got=%s", ife.Elif.Alternative.InferredType.Type)
	}

	ife2, ok := zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
	if !ok {
		t.Fatalf("expecting a If expression. got=%T", zooFlow["rate2"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression)
	}

	if ife2.InferredType.Type != "INT" {
		t.Fatalf("if expression not typed correctly. got=%s", ife2.InferredType.Type)
	}

	if ife2.Condition.(*ast.InfixExpression).InferredType.Type != "BOOL" {
		t.Fatalf("if condition not typed correctly. got=%s", ife2.Condition.(*ast.InfixExpression).InferredType.Type)
	}

	if ife2.Consequence.InferredType.Type != "INT" {
		t.Fatalf("if consequence block not typed correctly. got=%s", ife2.Consequence.InferredType.Type)
	}

	if ife2.Elif.InferredType.Type != "INT" {
		t.Fatalf("if else if block not typed correctly. got=%s", ife2.Elif.InferredType.Type)
	}

	if ife2.Elif.Condition.(*ast.InfixExpression).InferredType.Type != "BOOL" {
		t.Fatalf("if else if condition not typed correctly. got=%s", ife2.Elif.Condition.(*ast.InfixExpression).InferredType.Type)
	}

	if ife2.Elif.Consequence.InferredType.Type != "INT" {
		t.Fatalf("if else if consequence block not typed correctly. got=%s", ife2.Elif.Consequence.InferredType.Type)
	}

	if ife2.Elif.Alternative.InferredType.Type != "FLOAT" {
		t.Fatalf("if alternative block not typed correctly. got=%s", ife2.Elif.Alternative.InferredType.Type)
	}

}

func TestComplexStruct(t *testing.T) {
	test := `spec test1;
			def str = stock{
				foo: 3,
			};

			def str2 = stock{
				bar: new str,
			};

			def str3 = flow{
				buzz: new str2,
				fizz: func{
					buzz.bar.foo <- 5;
				},
				bash: new str,
				foosh: func{
					bash.foo <- 5;
				},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	str := checker.SpecStructs["test1"]

	str2, _ := str.FetchStock("str2")
	inst, ok := str2["bar"].(*ast.StructInstance)
	if !ok {
		t.Fatalf("property is not an instance. got=%T", str2["bar"])
	}

	if inst.Type() != "STOCK" {
		t.Fatalf("instance has wrong type. got=%s", inst.Type())
	}

	fl, _ := str.FetchFlow("str3")

	inst2, ok := fl["buzz"].(*ast.StructInstance)
	if !ok {
		t.Fatalf("property is not an instance. got=%T", fl["buzz"])
	}

	if inst2.Type() != "STOCK" {
		t.Fatalf("instance has wrong type. got=%s", inst2.Type())
	}

	if inst2.Complex {
		t.Fatalf("instance not should be complex")
	}

	inst3, ok := fl["bash"].(*ast.StructInstance)
	if !ok {
		t.Fatalf("property is not an instance. got=%T", fl["bash"])
	}

	if inst3.Type() != "STOCK" {
		t.Fatalf("instance has wrong type. got=%s", inst3.Type())
	}

	if inst3.Complex {
		t.Fatalf("instance not should be complex")
	}
}

func TestReallyComplexStruct(t *testing.T) {
	test := `spec test1;
			def str = stock{
				foo: 3,
			};

			def str2 = stock{
				bar: new str,
			};

			def str3 = stock{
				foosh: new str2,
			};

			def fl = flow{
				buzz: new str3,
				fizz: func{
					buzz.foosh.bar.foo <- 5;
				},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on valid expression. got=%s", err)
	}

	str := checker.SpecStructs["test1"]

	str3, _ := str.FetchStock("str3")
	inst, ok := str3["foosh"].(*ast.StructInstance)
	if !ok {
		t.Fatalf("property is not an instance. got=%T", str3["foosh"])
	}

	if inst.Type() != "STOCK" {
		t.Fatalf("instance has wrong type. got=%s", inst.Type())
	}

}

func TestInvalidAssert(t *testing.T) {
	test := `spec test1;
			const a = 2.3;

			assert a + 5;
	`
	_, err := prepTest(test, true)

	actual := "assert statement not testing a Boolean expression. got=FLOAT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestInvalidAssert2(t *testing.T) {
	test := `spec test1;
			const a = 2.3;

			assert 5 + a;
	`
	_, err := prepTest(test, true)

	actual := "assert statement not testing a Boolean expression. got=FLOAT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestInvalidAssert3(t *testing.T) {
	test := `spec test1;
			const a = 2.3;

			assert true + a;
	`
	_, err := prepTest(test, true)

	actual := "invalid expression: got=BOOL + FLOAT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestValidAssert(t *testing.T) {
	test := `spec test1;
			const a = 2.3;
			
			assert a > 5;
	`
	_, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

}

func TestInvalidInfix(t *testing.T) {
	test := `spec test1;
			def test= stock{
				a: func{ 2 + "world";},
			};
	`
	_, err := prepTest(test, true)

	actual := "type mismatch: got=INT,STRING"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestInvalidInfix2(t *testing.T) {
	test := `spec test1;
			def test = stock{
				a: func{"hello" + 4;},
			};
	`
	_, err := prepTest(test, true)

	actual := "type mismatch: got=STRING,INT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestRedeclareError(t *testing.T) {
	test := `spec test1;
			def test = stock{
				a: true,
				b: func{
					a = 2.3;
				},
			};
	`
	_, err := prepTest(test, true)

	actual := "cannot redeclare variable a is type BOOL got FLOAT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}

}

func TestValidCompoundAssert(t *testing.T) {
	test := `spec test1;
			const a = 2.3;
			
			assert a > 5 && b == 4 || c != "hello!";
	`
	_, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

}

func TestPrefix(t *testing.T) {
	test := `spec test1;
			const b = -2.3;

			def test = flow{
				a: func{!2.3;},
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	testv, _ := consts.FetchFlow("test")
	a := testv["a"].(*ast.FunctionLiteral).Body.Statements[0].(*ast.ExpressionStatement).Expression

	if a.(*ast.PrefixExpression).InferredType.Type != "BOOL" {
		t.Fatalf("Constant a does not have an boolean type. got=%s", a.(*ast.Boolean).InferredType.Type)
	}

	float, ok := a.(*ast.PrefixExpression).Right.(*ast.FloatLiteral)
	if !ok {
		t.Fatalf("prefix base is not a float. got=%T", a.(*ast.PrefixExpression).Right)
	}

	if float.InferredType.Type != "FLOAT" {
		t.Fatalf("Prefix base does not have a float type. got=%s", float.InferredType.Type)
	}

	b, _ := consts.FetchConstant("b")
	if b.(*ast.FloatLiteral).InferredType.Type != "FLOAT" {
		t.Fatalf("Constant a does not have an float type. got=%s", b.(*ast.FloatLiteral).InferredType.Type)
	}

}

func TestNatural(t *testing.T) {
	test := `spec test1;
			const a = natural(2);
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	a, _ := consts.FetchConstant("a")

	if a.(*ast.Natural).InferredType.Type != "NATURAL" {
		t.Fatalf("Constant a does not have an natural type. got=%s", a.(*ast.Natural).InferredType.Type)
	}

}

func TestBoolean(t *testing.T) {
	test := `spec test1;
			const a = true;
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	a, _ := consts.FetchConstant("a")

	if a.(*ast.Boolean).InferredType.Type != "BOOL" {
		t.Fatalf("Constant a does not have an Boolean type. got=%s", a.(*ast.Boolean).InferredType.Type)
	}

}

func TestString(t *testing.T) {
	test := `spec test1;
			const a = "Hello!";
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	consts := checker.SpecStructs["test1"]
	a, _ := consts.FetchConstant("a")

	if a.(*ast.StringLiteral).InferredType.Type != "STRING" {
		t.Fatalf("Constant a does not have a string type. got=%s", a.(*ast.StringLiteral).InferredType.Type)
	}

}

func TestIntPara(t *testing.T) {
	test := `spec test1;
			def st = stock{
				value: 3,
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	spec := checker.SpecStructs["test1"]

	val, _ := spec.FetchStock("st")

	if val["value"].(*ast.IntegerLiteral).InferredType.Type != "INT" {
		t.Fatalf("Variable a does not have a int type. got=%s", val["value"].(*ast.Boolean).InferredType.Type)
	}

}
func TestBooleanPara(t *testing.T) {
	test := `spec test1;
			def st = stock{
				value: true,
			};
	`
	checker, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

	spec := checker.SpecStructs["test1"]

	val, _ := spec.FetchStock("st")

	if val["value"].(*ast.Boolean).InferredType.Type != "BOOL" {
		t.Fatalf("Variable a does not have a bool type. got=%s", val["value"].(*ast.Boolean).InferredType.Type)
	}

}

func TestTempValues(t *testing.T) {
	test := `spec test1;
			def fl = flow{
				value: func{
					x = 4;
				},
			};
	`
	_, err := prepTest(test, true)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

}

func TestComponents(t *testing.T) {
	test := `system test;

	component foo = states{
		x: 8,
		initial: sfunc{
			if this.x > 10{
				stay();
			}else{
				advance(this.alarm);
			}
		},
		alarm: sfunc{
			advance(this.close);
		},
		close: sfunc{
			stay();
		},
	};
	`
	_, err := prepTest(test, false)

	if err != nil {
		t.Fatalf("Type checking failed on a valid expression. got=%s", err)
	}

}

func TestSwapError(t *testing.T) {
	test := `spec test;
	def s1 = stock{
		a: 10,
	};
	
	def f1 = flow{
		x: new s1,
		f: func{
			x.a -> 2;
		},
	};

	run init{f2 = new f1;
		f2.x = 2.3;
		} {}
	`

	_, err := prepTest(test, true)

	actual := "cannot redeclare variable f2.x is type STOCK got FLOAT"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}
}

func TestSwapError2(t *testing.T) {
	test := `spec test;
	def s1 = stock{
		a: 10,
	};

	def s2 = stock{
		b: 10,
	};
	
	def f1 = flow{
		x: new s1,
		f: func{
			x.a -> 2;
		},
	};

	run init{f2 = new f1;
		f2.x = new s2;
		} {	}
	`

	_, err := prepTest(test, true)

	actual := "cannot redeclare variable f2.x is instance of test.s1 got test.s2"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}
}

func TestSwapError3(t *testing.T) {
	test := `spec test;
	def s1 = stock{
		a: 10,
	};

	def s2 = stock{
		b: 10,
	};
	
	def f1 = flow{
		x: new s1,
		f: func{
			x.a -> 2;
		},
	};

	run init{f2 = new f1;
		s = new s2;
		f2.x = s;} {
	}
	`

	_, err := prepTest(test, true)

	actual := "cannot redeclare variable f2.x is instance of test.s1 got test.s2"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}
}

func TestIndexError(t *testing.T) {
	test := `spec test;
	const a = 10;
	assert a[2];
	`

	_, err := prepTest(test, true)

	actual := "variable a is a constant cannot access by index"

	if err == nil || err.Error() != actual {
		t.Fatalf("Type checking failed to catch invalid expression. got=%s", err)
	}
}

// --- unfunc type checker tests ---
//
// Stocks and components live in separate file types (fspec vs fsystem), so the
// full parse pipeline can't combine them in tests. These tests construct the
// Checker and SpecRecord directly.

// makeUnfuncChecker builds a Checker pre-loaded with a "test1" spec whose
// "generic" stock has the given fields.
func makeUnfuncChecker(fields ...string) *Checker {
	sr := preprocess.NewSpecRecord()
	sr.SpecName = "test1"
	stockFields := make(map[string]ast.Node)
	for _, f := range fields {
		stockFields[f] = &ast.StringLiteral{Value: `"` + f + `"`}
	}
	sr.AddStock("generic", stockFields)

	return &Checker{
		SpecStructs: map[string]*preprocess.SpecRecord{"test1": sr},
		Instances:   make(map[string]*ast.StructInstance),
		temps:       make(map[string]*ast.Type),
	}
}

// paramCall builds a ParameterCall with Spec="test1" and Value=[stock, field].
func paramCall(stock, field string) *ast.ParameterCall {
	return &ast.ParameterCall{
		Value: []string{stock, field},
		Spec:  "test1",
	}
}

func TestUnfuncValidFields(t *testing.T) {
	c := makeUnfuncChecker("name", "id")
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "name"),
		Emits:    []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on valid unfunc. got=%s", err)
	}
}

func TestUnfuncUnknownStock(t *testing.T) {
	c := makeUnfuncChecker("name", "id")
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("doesNotExist", "name"),
		Emits:    []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught reference to nonexistent stock")
	}
}

func TestUnfuncUnknownField(t *testing.T) {
	c := makeUnfuncChecker("name", "id")
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "name"),
		Emits:    []ast.Expression{paramCall("generic", "nonexistent")},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught reference to nonexistent field")
	}
}

func TestUnfuncCompoundRequiresValid(t *testing.T) {
	c := makeUnfuncChecker("id", "joinId")
	uf := &ast.UnfuncLiteral{
		Requires: &ast.InfixExpression{
			Token:    ast.Token{Type: "AND", Literal: "&&"},
			Left:     paramCall("generic", "id"),
			Operator: "&&",
			Right:    paramCall("generic", "joinId"),
		},
		Emits: []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on valid compound unfunc. got=%s", err)
	}
}

func TestUnfuncCompoundRequiresInvalidField(t *testing.T) {
	// "joinId" is not in the stock — only "id" is.
	c := makeUnfuncChecker("id")
	uf := &ast.UnfuncLiteral{
		Requires: &ast.InfixExpression{
			Token:    ast.Token{Type: "AND", Literal: "&&"},
			Left:     paramCall("generic", "id"),
			Operator: "&&",
			Right:    paramCall("generic", "joinId"),
		},
		Emits: []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught missing field in compound requires")
	}
}

func TestEmitArithRHSValid(t *testing.T) {
	c := makeUnfuncChecker("id", "count")
	rhs := &ast.InfixExpression{
		Token:    ast.Token{Type: "PLUS", Literal: "+"},
		Left:     paramCall("generic", "count"),
		Operator: "+",
		Right:    &ast.IntegerLiteral{Value: 1},
	}
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "count"),
		Operator: "=",
		Right:    rhs,
	}
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "id"),
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on valid arithmetic emit: %s", err)
	}
}

func TestEmitArithRHSUnknownField(t *testing.T) {
	c := makeUnfuncChecker("id", "count")
	rhs := &ast.InfixExpression{
		Token:    ast.Token{Type: "PLUS", Literal: "+"},
		Left:     paramCall("generic", "nonexistent"),
		Operator: "+",
		Right:    &ast.IntegerLiteral{Value: 1},
	}
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "count"),
		Operator: "=",
		Right:    rhs,
	}
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "id"),
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught unknown field in emit RHS")
	}
}

func TestEmitDuplicateTarget(t *testing.T) {
	c := makeUnfuncChecker("id", "count")
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "id"),
		Emits: []ast.Expression{
			paramCall("generic", "count"),
			paramCall("generic", "count"),
		},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught duplicate emit target")
	}
	if !strings.Contains(err.Error(), "duplicate target") {
		t.Fatalf("unexpected error: %q", err.Error())
	}
}

func TestUnfuncNoRequires(t *testing.T) {
	// Requires == nil should pass type checking without error.
	c := makeUnfuncChecker("id")
	uf := &ast.UnfuncLiteral{
		Requires: nil,
		Emits:    []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking should pass with nil Requires, got: %s", err)
	}
}

func TestEmitLiteralAssignValid(t *testing.T) {
	// emits stock.x = 5 — literal RHS should pass type checking.
	c := makeUnfuncChecker("id", "count")
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "count"),
		Operator: "=",
		Right:    &ast.IntegerLiteral{Value: 5},
	}
	uf := &ast.UnfuncLiteral{
		Requires: paramCall("generic", "id"),
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on literal emit RHS: %s", err)
	}
}

func TestEmitFieldToFieldValid(t *testing.T) {
	// emits stock.dst = stock.src — field-to-field should pass type checking.
	c := makeUnfuncChecker("src", "dst")
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "dst"),
		Operator: "=",
		Right:    paramCall("generic", "src"),
	}
	uf := &ast.UnfuncLiteral{
		Requires: nil,
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on field-to-field emit: %s", err)
	}
}

func TestEmitFieldArithmeticValid(t *testing.T) {
	// emits stock.result = stock.a + stock.b — two field operands.
	c := makeUnfuncChecker("a", "b", "result")
	rhs := &ast.InfixExpression{
		Token:    ast.Token{Type: "PLUS", Literal: "+"},
		Left:     paramCall("generic", "a"),
		Operator: "+",
		Right:    paramCall("generic", "b"),
	}
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "result"),
		Operator: "=",
		Right:    rhs,
	}
	uf := &ast.UnfuncLiteral{
		Requires: nil,
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on two-field arithmetic emit: %s", err)
	}
}

func TestEmitFieldArithmeticUnknownField(t *testing.T) {
	// emits stock.result = stock.a + stock.nonexistent — should fail.
	c := makeUnfuncChecker("a", "result")
	rhs := &ast.InfixExpression{
		Token:    ast.Token{Type: "PLUS", Literal: "+"},
		Left:     paramCall("generic", "a"),
		Operator: "+",
		Right:    paramCall("generic", "nonexistent"),
	}
	assign := &ast.InfixExpression{
		Token:    ast.Token{Type: "ASSIGN", Literal: "="},
		Left:     paramCall("generic", "result"),
		Operator: "=",
		Right:    rhs,
	}
	uf := &ast.UnfuncLiteral{
		Requires: nil,
		Emits:    []ast.Expression{assign},
	}
	_, err := c.typecheck(uf)
	if err == nil {
		t.Fatal("type checking should have caught unknown field in two-operand arithmetic emit")
	}
}

func TestEmitMultipleLiteralsValid(t *testing.T) {
	// emits stock.x = 5, stock.y = 10 — two distinct literal assignments.
	c := makeUnfuncChecker("x", "y")
	makeAssign := func(field string, val int64) *ast.InfixExpression {
		return &ast.InfixExpression{
			Token:    ast.Token{Type: "ASSIGN", Literal: "="},
			Left:     paramCall("generic", field),
			Operator: "=",
			Right:    &ast.IntegerLiteral{Value: val},
		}
	}
	uf := &ast.UnfuncLiteral{
		Requires: nil,
		Emits:    []ast.Expression{makeAssign("x", 5), makeAssign("y", 10)},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on multiple literal emits: %s", err)
	}
}

func TestUnfuncRequiresGroupedValid(t *testing.T) {
	// (a.x && b.y) || !c.z — grouped expression should pass type checking.
	c := makeUnfuncChecker("id", "joinId", "deleted")
	inner := &ast.InfixExpression{
		Token:    ast.Token{Type: "AND", Literal: "&&"},
		Left:     paramCall("generic", "id"),
		Operator: "&&",
		Right:    paramCall("generic", "joinId"),
	}
	notExpr := &ast.PrefixExpression{
		Token:    ast.Token{Type: "NOT", Literal: "!"},
		Operator: "!",
		Right:    paramCall("generic", "deleted"),
	}
	outer := &ast.InfixExpression{
		Token:    ast.Token{Type: "OR", Literal: "||"},
		Left:     inner,
		Operator: "||",
		Right:    notExpr,
	}
	uf := &ast.UnfuncLiteral{
		Requires: outer,
		Emits:    []ast.Expression{paramCall("generic", "id")},
	}
	_, err := c.typecheck(uf)
	if err != nil {
		t.Fatalf("type checking failed on grouped requires expression: %s", err)
	}
}

func TestStockInheritance(t *testing.T) {
	test := `spec test1;
def generic = stock{
	id: "entity primary key",
	name: "entity name",
};
def person = stock{
	extends generic,
	occupation: "the person's job",
};
`
	checker, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checking failed: %s", err)
	}

	spec := checker.SpecStructs["test1"]
	personFields, ferr := spec.FetchStock("person")
	if ferr != nil {
		t.Fatalf("could not fetch person stock: %s", ferr)
	}

	if _, ok := personFields["id"]; !ok {
		t.Fatal("person should have inherited field 'id' from generic")
	}
	if _, ok := personFields["name"]; !ok {
		t.Fatal("person should have inherited field 'name' from generic")
	}
	if _, ok := personFields["occupation"]; !ok {
		t.Fatal("person should have own field 'occupation'")
	}
	if len(personFields) != 3 {
		t.Fatalf("person should have 3 fields, got %d", len(personFields))
	}
}

func TestStockInheritanceWithExclude(t *testing.T) {
	test := `spec test1;
def generic = stock{
	id: "entity primary key",
	name: "entity name",
	age: "entity age",
};
def person = stock{
	extends generic,
	occupation: "the person's job",
	exclude age,
};
`
	checker, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checking failed: %s", err)
	}

	spec := checker.SpecStructs["test1"]
	personFields, _ := spec.FetchStock("person")

	if _, ok := personFields["age"]; ok {
		t.Fatal("person should not have excluded field 'age'")
	}
	if _, ok := personFields["id"]; !ok {
		t.Fatal("person should have inherited field 'id'")
	}
	if _, ok := personFields["name"]; !ok {
		t.Fatal("person should have inherited field 'name'")
	}
	if len(personFields) != 3 {
		t.Fatalf("person should have 3 fields (id, name, occupation), got %d", len(personFields))
	}
}

func TestStockInheritanceMultiLevel(t *testing.T) {
	test := `spec test1;
def grandparent = stock{
	id: "primary key",
};
def parent = stock{
	extends grandparent,
	name: "name value",
};
def child = stock{
	extends parent,
	occupation: "job",
};
`
	checker, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checking failed: %s", err)
	}

	spec := checker.SpecStructs["test1"]
	childFields, ferr := spec.FetchStock("child")
	if ferr != nil {
		t.Fatalf("could not fetch child stock: %s", ferr)
	}

	for _, field := range []string{"id", "name", "occupation"} {
		if _, ok := childFields[field]; !ok {
			t.Fatalf("child should have field %q", field)
		}
	}
	if len(childFields) != 3 {
		t.Fatalf("child should have 3 fields, got %d", len(childFields))
	}
}

func TestStockExcludeNonInheritedFieldError(t *testing.T) {
	test := `spec test1;
def generic = stock{
	id: "entity primary key",
	name: "entity name",
};
def person = stock{
	extends generic,
	exclude occupation,
};
`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("should have errored: excluding a field not in parent")
	}
}

func TestStockExtendsUnknownParentError(t *testing.T) {
	test := `spec test1;
def person = stock{
	extends nonexistent,
	occupation: "the person's job",
};
`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("should have errored: extending a nonexistent stock")
	}
}

func TestUnknownBoolHintInArithmetic(t *testing.T) {
	test := `spec test1;
		def s = stock{ x: unknown(false), };
		def f = flow{ s: new s,
			bar: func{ s.x <- 1; },
		};
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("type checker should reject bool-hinted unknown used in arithmetic")
	}
	actual := "invalid expression: got=BOOL + INT"
	if err.Error() != actual {
		t.Fatalf("wrong error message. got=%s", err)
	}
}

func TestUnknownIntHintAssignedBool(t *testing.T) {
	test := `spec test1;
		def s = stock{ x: unknown(0), };
		def f = flow{ s: new s,
			bar: func{ s.x <- true; },
		};
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("type checker should reject bool assigned to int-hinted unknown")
	}
	actual := "invalid expression: got=INT + BOOL"
	if err.Error() != actual {
		t.Fatalf("wrong error message. got=%s", err)
	}
}

func TestUnknownRealHintInBoolAssume(t *testing.T) {
	test := `spec test1;
		def s = stock{ x: unknown(0.0), };
		assume s.x && true;
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("type checker should reject real-hinted unknown in boolean assume")
	}
	if !strings.HasPrefix(err.Error(), "invalid expression: got=FLOAT && BOOL") {
		t.Fatalf("wrong error message. got=%s", err)
	}
}

func TestUnknownBoolHintComparedWithNumeric(t *testing.T) {
	test := `spec test1;
		def s = stock{ x: unknown(false), };
		assert s.x > 0 always;
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("type checker should reject bool-hinted unknown compared with numeric")
	}
	if !strings.HasPrefix(err.Error(), "invalid expression: got=BOOL > INT") {
		t.Fatalf("wrong error message. got=%s", err)
	}
}

func TestUnknownTypedHintsValidOK(t *testing.T) {
	test := `spec test1;
		def s = stock{
			amount: unknown(0.0),
			count: unknown(0),
			flagged: unknown(false),
		};
		assume s.amount >= 0.0;
		assume s.count >= 0;
		assume !s.flagged || s.amount > 0.0;
		assert s.amount >= 0.0 always;
	`
	_, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected valid typed-unknown spec. got=%s", err)
	}
}

func TestParamTypeHints(t *testing.T) {
	test := `spec test1;
		def s = stock{
			amount: param(0.0),
			count: param(0),
			flagged: param(false),
		};
		assert s.amount >= 0.0 always;
	`
	checker, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected valid param spec. got=%s", err)
	}

	spec := checker.SpecStructs["test1"]
	testv, _ := spec.FetchStock("s")

	cases := []struct {
		field    string
		wantType string
	}{
		{"amount", "FLOAT"},
		{"count", "INT"},
		{"flagged", "BOOL"},
	}

	for _, tc := range cases {
		node := testv[tc.field]
		p, ok := node.(*ast.Param)
		if !ok {
			t.Fatalf("field %s: expected *ast.Param, got %T", tc.field, node)
		}
		if p.InferredType.Type != tc.wantType {
			t.Fatalf("field %s: expected InferredType %s, got %s", tc.field, tc.wantType, p.InferredType.Type)
		}
	}
}

func prepTest(test string, specType bool) (*Checker, error) {
	flags := make(map[string]bool)
	flags["specType"] = specType
	flags["testing"] = true
	flags["skipRun"] = false

	l, _ := listener.Execute(test, "", flags)

	pre, err := preprocess.Execute(l)
	if err != nil {
		return nil, err
	}
	ty := NewTypeChecker(pre)
	_, err = ty.Check(pre.Processed)
	return ty, err
}

// --- multiple keyword type checker tests ---

func TestMultipleOnFlowOK(t *testing.T) {
	test := `spec test1;
			def tub = stock{ level: 5, };
			def faucet = flow{
				water: new tub,
				in: func{ water.level <- 10; },
			};
			run init{l = multiple faucet;}{l.in;}
		`
	_, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checking failed on valid multiple flow: %s", err)
	}
}

func TestMultipleOnStockError(t *testing.T) {
	test := `spec test1;
			def tub = stock{ level: 5, };
			run init{l = multiple tub;}{};
		`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatalf("expected type error for `multiple` on stock, got none")
	}
	if !strings.Contains(err.Error(), "`multiple` is only valid for flows") {
		t.Fatalf("expected error about multiple only valid for flows, got: %s", err)
	}
}

// --- ::inconsistent annotation type checker tests ---

func TestAnnotationTypeCheckOK(t *testing.T) {
	test := `spec test1;
		x     = "this is a duck";
		swims = "swims";
		flies = "flies";

		x::inconsistent{
			true-when  swims,
			false-when flies,
		};
	`
	checker, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected valid annotation. got=%s", err)
	}
	// Target should be registered as INCONSISTENT in temps after type check.
	ty, ok := checker.temps["x"]
	if !ok {
		t.Fatal("expected 'x' to be marked INCONSISTENT in type checker temps")
	}
	if ty.Type != "INCONSISTENT" {
		t.Fatalf("expected INCONSISTENT type for 'x', got %s", ty.Type)
	}
}

func TestAnnotationAssertBoolOK(t *testing.T) {
	// assert x = true/false against an INCONSISTENT variable should type-check fine.
	test := `spec test1;
		x     = "this is a duck";
		swims = "swims";
		flies = "flies";

		x::inconsistent{
			true-when  swims,
			false-when flies,
		};

		assert x = true always;
	`
	_, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected assert x = true on INCONSISTENT variable. got=%s", err)
	}
}

func TestAnnotationAssertBelnapOK(t *testing.T) {
	// assert x = both/neither against an INCONSISTENT variable should type-check fine.
	test := `spec test1;
		x     = "this is a duck";
		swims = "swims";
		flies = "flies";

		x::inconsistent{
			true-when  swims,
			false-when flies,
		};

		assert x = both always;
	`
	_, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected assert x = both on INCONSISTENT variable. got=%s", err)
	}
}

func TestAnnotationWeightedOK(t *testing.T) {
	test := `spec test1;
		x     = "this is a duck";
		swims = "swims";
		flies = "flies";

		x::inconsistent{
			true-when  swims  2,
			false-when flies  3,
		};
	`
	_, err := prepTest(test, true)
	if err != nil {
		t.Fatalf("type checker rejected valid weighted annotation. got=%s", err)
	}
}

func TestUnfuncCallFromRunBlockErrors(t *testing.T) {
	// Calling an unfunc directly (e.g. t.fn in a run block) should produce a
	// clear error rather than a nil-dereference panic.
	sr := preprocess.NewSpecRecord()
	sr.SpecName = "test1"
	sr.Index("FLOW", "myFlow")
	sr.AddFlow("myFlow", map[string]ast.Node{
		"fn": &ast.UnfuncLiteral{
			ProcessedName: []string{"test1", "myFlow", "fn"},
		},
	})

	c := &Checker{
		SpecStructs: map[string]*preprocess.SpecRecord{"test1": sr},
		Instances:   make(map[string]*ast.StructInstance),
		temps:       make(map[string]*ast.Type),
	}

	pc := &ast.ParameterCall{
		ProcessedName: []string{"test1", "myFlow", "fn"},
	}
	_, err := c.lookupCallType(pc)
	if err == nil {
		t.Fatal("expected error when calling an unfunc, got nil")
	}
	if !strings.Contains(err.Error(), "is an unimplemented function and cannot be called") {
		t.Fatalf("unexpected error message: %s", err)
	}
}

func TestAnnotationNonBoolEvidenceFails(t *testing.T) {
	// A Real-typed constant used as evidence should be a type error.
	test := `spec test1;
		body_temp = 36.5;
		x         = "feverish";
		swims      = "swims";

		x::inconsistent{
			true-when  body_temp,
			false-when swims,
		};
	`
	_, err := prepTest(test, true)
	if err == nil {
		t.Fatal("expected type error for non-boolean evidence, got nil")
	}
}
