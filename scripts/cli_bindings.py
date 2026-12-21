"""Generate typed CLI adapters to existing services. Never generate command paths."""

import json
import re
import subprocess

from api_spec import binding_shape, go_type_name, operations_for


def strings(values):
    return "[]string{" + ",".join(map(json.dumps, values)) + "}"


def model(media):
    ref = media["content"]["application/json"]["schema"]["$ref"]
    return "api." + go_type_name(ref.split("/")[-1])


# pflag constructor and default. The generated Go assignment checks the actual API type.
FLAGS = {"string": ("String", '""'), "date": ("String", '""'), "strings": ("StringArray", "nil"),
         "boolean": ("Bool", "false"), "integer": ("Int", "0"), "int32": ("Int32", "0"),
         "int64": ("Int64", "0")}


def input_flags(params, fields, imports):
    if not fields:
        return ""
    imports.add("github.com/spf13/cobra")
    setup, read = [], []
    for field in fields:
        name = field["name"].replace("_", "-")
        key = json.dumps(name)
        prop = go_type_name(field["name"])
        kind, choices = field["kind"], field["choices"]
        flag, default = FLAGS[kind]
        help_text = field["help"].replace("`", "")
        if choices:
            help_text += " (" + ", ".join(choices) + ")"
        var = "flag" + prop
        prefix = "" if kind == "date" else f"{var} := "
        setup.append(f'{prefix}cmd.Flags().{flag}({key},{default},{json.dumps(help_text)})')
        if field["required"]:
            setup.append(f"_ = cmd.MarkFlagRequired({key})")
        read.append(f"if cmd.Flags().Changed({key}) {{")
        value = var
        if kind == "date":
            value = "value"
            read.extend([f"value,err := parseDateFlag(cmd,{key})", "if err!=nil{return input,err}"])
        elif choices:
            value = "value"
            imports.update(("fmt", "slices"))
            enum = params + prop
            many = kind == "strings"
            if many:
                read.extend([f"values:=make([]{enum},0,len(*{var}))", f"for _,v:=range *{var} {{"])
            else:
                read.append(f"v:=*{var}")
            message = json.dumps(f"--{name} must be one of " + ", ".join(choices))
            read.append(f'if !slices.Contains({strings(choices)},v){{return input,usageError{{fmt.Errorf("%s",{message})}}}}')
            if many:
                read.extend([f"values=append(values,{enum}(v))", "}", "value:=&values"])
            else:
                read.extend([f"typed:={enum}(v)", "value:=&typed"])
        read.append(f'input.{prop}={"*" if field["required"] else ""}{value}')
        read.append("}")
    setup_code, read_code = '\n'.join(setup), '\n'.join(read)
    return f'''Flags:func(cmd *cobra.Command) func()({params},error){{
        {setup_code}
        return func()({params},error){{
            var input {params}
            {read_code}
            return input,nil
        }}
    }},'''


def check_service_method(op, method):
    # Some reads and writes have identical Go signatures. Reject unrelated
    # verbs (e.g. Paywalls.Publish) while allowing noun reads like Metrics.Overview.
    verb, _, resource = op["operationId"].partition("-")
    if op["method"] == "GET":
        noun = go_type_name(resource.split("-")[0])
        if method != noun and not re.match(r"(Get|List)([A-Z]|$)", method):
            raise ValueError("expected a read service method")
        return
    prefix = "Delete" if op["method"] == "DELETE" else go_type_name(verb)
    if not re.match(prefix + r"([A-Z]|$)", method):
        raise ValueError(f"{op['method']} operation requires a {prefix} service method")


def adapter(spec, op, method="", mode="", *, imports):
    name = go_type_name(op["operationId"])
    item = op.get("x-rc-page-item")
    ids = [p for p in op.get("parameters", []) if p.get("in") == "path"][1:]
    meta = (f'binding{{ID:{json.dumps(op["operationId"])},Method:"{op["method"]}",'
            f'Summary:{json.dumps(op.get("summary", ""))},Args:{strings(p["name"] for p in ids)}}}')
    decl = f"var {name}Binding = "
    if method == "custom" and item and not mode:
        return decl + meta

    response, fields = binding_shape(spec, op, filters=mode == "filters")
    if mode not in ("", "error", "filters") or (mode == "error" and op["method"] != "DELETE"):
        raise ValueError("invalid binding mode")
    if not method:
        if item or any(p["in"] != "path" for p in op["parameters"]):
            raise ValueError("lists and queries require a service method")
        method = name  # Direct client calls are always derived from operationId.
    elif not re.fullmatch(r"[A-Z]\w*\.[A-Z]\w*", method):
        raise ValueError("expected a service method")
    elif not item:
        check_service_method(op, method.split(".")[1])

    imports.add("github.com/revenuecat/cli/internal/api")
    params = "struct{}"
    args = ["t.Ctx", "t.project"]
    setup = ""
    uuid_args = []
    if item:
        if ids:
            args.append("t.id")
        args.append("opts")
        if mode == "filters":
            params = f"api.{name}Params"
            args.append("input")
        kind = f"listBinding[api.{item},{params}]"
        callback = f"Fetch:func(t operationTarget,opts api.ListOptions,input {params})(*api.Page[api.{item}],error)"
    else:
        for i, param in enumerate(ids):
            if param["schema"].get("format") == "uuid":
                imports.add("github.com/google/uuid")
                uuid_args.append(str(i))
                setup += f"id{i},err := uuid.Parse(args[{i}])\nif err!=nil{{return nil,err}}\n"
                args.append(f"id{i}")
            else:
                args.append(f"args[{i}]")
        result = "struct{}" if mode == "error" else "api." + go_type_name(response)
        if "requestBody" in op:
            params = model(op["requestBody"])
            args.append("input")
        kind = f"actionBinding[{params},{result}]"
        callback = f"Call:func(t operationTarget,args []string,input {params})(*{result},error)"
    uuid_field = "UUIDArgs:[]int{" + ",".join(uuid_args) + "}," if uuid_args else ""
    prefix = "nil, " if mode == "error" else ""
    return f'''{decl}{kind}{{
    binding:{meta},{uuid_field}
    {input_flags(params, fields, imports)}
    {callback}{{
        {setup}return {prefix}t.client.{method}({", ".join(args)})
    }},
}}'''


def generate(spec, selected, target):
    ops = operations_for(spec)
    blocks = []
    imports = set()
    seen = set()
    for line in selected.read_text().splitlines():
        parts = line.partition("#")[0].split()
        if not parts:
            continue
        key, *options = parts
        if key not in ops or key in seen:
            raise ValueError(f"Unknown or duplicate binding: {key}")
        seen.add(key)
        try:
            blocks.append(adapter(spec, ops[key], *options, imports=imports))
        except (ValueError, KeyError, TypeError) as error:
            raise ValueError(f"{key}: {error}") from error
    body = "\n\n".join(blocks)
    standard = sorted(path for path in imports if "/" not in path)
    external = sorted(imports.difference(standard))
    lines = [json.dumps(path) for path in standard] + [""] + [json.dumps(path) for path in external]
    header = '// Code generated by scripts/cli_bindings.py. DO NOT EDIT.\npackage cli\nimport (\n'
    source = header + "\n".join(lines) + "\n)\n\n" + body
    target.write_bytes(subprocess.check_output(["gofmt"], input=source.encode()))
