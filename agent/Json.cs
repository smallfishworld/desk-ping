using System;
using System.Collections.Generic;
using System.Globalization;
using System.Text;

namespace DeskPing
{
    /// <summary>极简 JSON：只处理协议需要的扁平对象（字符串/数字/布尔/null），避免引入外部依赖，保证单文件 exe。</summary>
    public static class Json
    {
        public static Dictionary<string, object> ParseObject(string text)
        {
            var result = new Dictionary<string, object>();
            if (string.IsNullOrWhiteSpace(text)) return result;
            int i = 0;
            SkipWs(text, ref i);
            if (i >= text.Length || text[i] != '{') return result;
            i++;
            while (i < text.Length)
            {
                SkipWs(text, ref i);
                if (i < text.Length && text[i] == '}') break;
                string key = ParseString(text, ref i);
                SkipWs(text, ref i);
                if (i < text.Length && text[i] == ':') i++;
                SkipWs(text, ref i);
                object value = ParseValue(text, ref i);
                if (key != null) result[key] = value;
                SkipWs(text, ref i);
                if (i < text.Length && text[i] == ',') { i++; continue; }
                if (i < text.Length && text[i] == '}') break;
            }
            return result;
        }

        private static object ParseValue(string s, ref int i)
        {
            if (i >= s.Length) return null;
            char c = s[i];
            if (c == '"') return ParseString(s, ref i);
            if (c == '{' || c == '[') { SkipComposite(s, ref i); return null; }
            int start = i;
            while (i < s.Length && s[i] != ',' && s[i] != '}') i++;
            string token = s.Substring(start, i - start).Trim();
            if (token == "null") return null;
            if (token == "true") return true;
            if (token == "false") return false;
            if (double.TryParse(token, NumberStyles.Any, CultureInfo.InvariantCulture, out double d)) return d;
            return token;
        }

        private static void SkipComposite(string s, ref int i)
        {
            int depth = 0;
            bool inStr = false;
            while (i < s.Length)
            {
                char c = s[i];
                if (inStr)
                {
                    if (c == '\\') i++;
                    else if (c == '"') inStr = false;
                }
                else
                {
                    if (c == '"') inStr = true;
                    else if (c == '{' || c == '[') depth++;
                    else if (c == '}' || c == ']') { depth--; if (depth == 0) { i++; return; } }
                }
                i++;
            }
        }

        private static string ParseString(string s, ref int i)
        {
            if (i >= s.Length || s[i] != '"') return null;
            i++;
            var sb = new StringBuilder();
            while (i < s.Length)
            {
                char c = s[i++];
                if (c == '"') break;
                if (c == '\\' && i < s.Length)
                {
                    char e = s[i++];
                    switch (e)
                    {
                        case 'n': sb.Append('\n'); break;
                        case 'r': sb.Append('\r'); break;
                        case 't': sb.Append('\t'); break;
                        case 'b': sb.Append('\b'); break;
                        case 'f': sb.Append('\f'); break;
                        case 'u':
                            if (i + 4 <= s.Length && int.TryParse(s.Substring(i, 4), NumberStyles.HexNumber, null, out int code))
                            {
                                sb.Append((char)code);
                                i += 4;
                            }
                            break;
                        default: sb.Append(e); break;
                    }
                }
                else sb.Append(c);
            }
            return sb.ToString();
        }

        private static void SkipWs(string s, ref int i)
        {
            while (i < s.Length && char.IsWhiteSpace(s[i])) i++;
        }

        public static string Escape(string s)
        {
            if (s == null) return "";
            var sb = new StringBuilder();
            foreach (char c in s)
            {
                switch (c)
                {
                    case '"': sb.Append("\\\""); break;
                    case '\\': sb.Append("\\\\"); break;
                    case '\n': sb.Append("\\n"); break;
                    case '\r': sb.Append("\\r"); break;
                    case '\t': sb.Append("\\t"); break;
                    default:
                        if (c < 0x20) sb.AppendFormat("\\u{0:x4}", (int)c);
                        else sb.Append(c);
                        break;
                }
            }
            return sb.ToString();
        }

        public static string GetString(Dictionary<string, object> obj, string key, string fallback = null)
        {
            return obj.TryGetValue(key, out object v) && v is string s ? s : fallback;
        }

        public static double GetNumber(Dictionary<string, object> obj, string key, double fallback = 0)
        {
            return obj.TryGetValue(key, out object v) && v is double d ? d : fallback;
        }
    }
}
