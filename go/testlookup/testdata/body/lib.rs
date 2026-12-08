#[cfg(test)]
mod tests {
    #[test]
    fn plain() { assert_eq!(1, 1); }

    #[tokio::test]
    async fn lifetimes<'a>(x: &'a str) { let c = '}'; let s = r#"raw " }"#; assert!(!s.is_empty()); }

    /* nested /* comment */ still */
    #[test]
    #[should_panic]
    pub fn ghost() { panic!("x") }
}
