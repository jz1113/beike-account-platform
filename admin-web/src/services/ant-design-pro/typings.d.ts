declare namespace API {
  type CurrentUser = {
    name?: string;
    avatar?: string;
    userid?: string;
    email?: string;
    signature?: string;
    title?: string;
    group?: string;
    tags?: { key?: string; label?: string }[];
    country?: string;
    access?: string;
    phone?: string;
    mustChangePwd?: boolean;
  };
}
