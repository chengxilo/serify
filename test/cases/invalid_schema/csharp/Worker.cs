// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

using System.Text; using Serify;
internal static class ISWorker {
    static byte[] Ser(FieldMap fm)=>Encoding.UTF8.GetBytes(fm.GetString("id"));
    static FieldMap Deser(byte[] d){var fm=new FieldMap();fm.SetString("id",Encoding.UTF8.GetString(d));return fm;}
    static void Main()=>Worker.RunSuite(new(){["invalid_schema"]=new(){["byte"]=(Ser,Deser)}});
}
